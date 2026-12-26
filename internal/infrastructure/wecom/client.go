// Package wecom provides an SSRF-safe Enterprise WeChat (WeCom) OAuth2 and Contacts API client.
package wecom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

const DefaultAPIBaseURL = "https://qyapi.weixin.qq.com"

type tokenCacheEntry struct {
	token     string
	expiresAt time.Time
}

// Client calls Enterprise WeChat OpenAPIs with automatic access_token caching & refresh.
type Client struct {
	httpClient *http.Client
	skipSSRF   bool
	mu         sync.Mutex
	tokens     map[string]tokenCacheEntry
}

// NewClient creates an SSRF-safe Enterprise WeChat API client.
func NewClient() *Client {
	return &Client{
		httpClient: secutils.NewSSRFSafeHTTPClient(secutils.SSRFSafeHTTPClientConfig{
			Timeout:      25 * time.Second,
			MaxRedirects: 3,
		}),
		tokens: make(map[string]tokenCacheEntry),
	}
}

// NewTestClient creates a Client using a custom http.Client (for unit test httptest servers).
func NewTestClient(hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{
		httpClient: hc,
		skipSSRF:   true,
		tokens:     make(map[string]tokenCacheEntry),
	}
}

func (c *Client) normalizeBaseURL(raw string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	if base == "" {
		return DefaultAPIBaseURL, nil
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("invalid wecom api_base_url: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", fmt.Errorf("wecom api_base_url must use https or http")
	}
	if !c.skipSSRF && base != DefaultAPIBaseURL {
		if err := secutils.ValidateURLForSSRF(base); err != nil {
			return "", fmt.Errorf("wecom api_base_url blocked by SSRF policy: %w", err)
		}
	}
	return base, nil
}

func tokenKey(baseURL, corpID, secret string) string {
	return baseURL + "|" + corpID + "|" + secret
}

// GetAccessToken returns a cached or freshly requested WeCom access_token.
func (c *Client) GetAccessToken(ctx context.Context, apiBaseURL, corpID, secret string, forceRefresh bool) (string, error) {
	base, err := c.normalizeBaseURL(apiBaseURL)
	if err != nil {
		return "", err
	}
	corpID = strings.TrimSpace(corpID)
	secret = strings.TrimSpace(secret)
	if corpID == "" || secret == "" {
		return "", errors.New("wecom corp_id and secret are required")
	}

	key := tokenKey(base, corpID, secret)
	if !forceRefresh {
		c.mu.Lock()
		entry, ok := c.tokens[key]
		c.mu.Unlock()
		if ok && entry.token != "" && time.Now().Add(4*time.Minute).Before(entry.expiresAt) {
			return entry.token, nil
		}
	}

	endpoint := fmt.Sprintf("%s/cgi-bin/gettoken?corpid=%s&corpsecret=%s",
		base, url.QueryEscape(corpID), url.QueryEscape(secret))
	var resp struct {
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := c.doGetJSON(ctx, endpoint, &resp); err != nil {
		return "", err
	}
	if resp.ErrCode != 0 || resp.AccessToken == "" {
		return "", fmt.Errorf("wecom gettoken failed (errcode=%d): %s", resp.ErrCode, resp.ErrMsg)
	}
	ttl := time.Duration(resp.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 7200 * time.Second
	}

	c.mu.Lock()
	c.tokens[key] = tokenCacheEntry{
		token:     resp.AccessToken,
		expiresAt: time.Now().Add(ttl),
	}
	c.mu.Unlock()
	return resp.AccessToken, nil
}

func isTokenExpiredErrCode(code int) bool {
	return code == 40014 || code == 42001 || code == 40001
}

func (c *Client) getWithToken(
	ctx context.Context,
	apiBaseURL, corpID, secret, pathAndQuery string,
	decode func(raw []byte) (int, error),
) error {
	base, err := c.normalizeBaseURL(apiBaseURL)
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := c.GetAccessToken(ctx, base, corpID, secret, attempt > 0)
		if err != nil {
			return err
		}
		sep := "?"
		if strings.Contains(pathAndQuery, "?") {
			sep = "&"
		}
		fullURL := base + pathAndQuery + sep + "access_token=" + url.QueryEscape(tok)
		raw, err := c.doGetBytes(ctx, fullURL)
		if err != nil {
			return err
		}
		errCode, decErr := decode(raw)
		if decErr != nil {
			return decErr
		}
		if isTokenExpiredErrCode(errCode) && attempt == 0 {
			continue
		}
		return nil
	}
	return nil
}

func (c *Client) doGetBytes(ctx context.Context, fullURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("wecom HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

func (c *Client) doGetJSON(ctx context.Context, fullURL string, target interface{}) error {
	raw, err := c.doGetBytes(ctx, fullURL)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

func (c *Client) postJSONWithToken(
	ctx context.Context,
	apiBaseURL, corpID, secret, pathAndQuery string,
	payload interface{},
	decode func(raw []byte) (int, error),
) error {
	base, err := c.normalizeBaseURL(apiBaseURL)
	if err != nil {
		return err
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := c.GetAccessToken(ctx, base, corpID, secret, attempt > 0)
		if err != nil {
			return err
		}
		sep := "?"
		if strings.Contains(pathAndQuery, "?") {
			sep = "&"
		}
		fullURL := base + pathAndQuery + sep + "access_token=" + url.QueryEscape(tok)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, strings.NewReader(string(bodyBytes)))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return err
		}
		raw, rErr := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
		resp.Body.Close()
		if rErr != nil {
			return rErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("wecom HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		errCode, decErr := decode(raw)
		if decErr != nil {
			return decErr
		}
		if isTokenExpiredErrCode(errCode) && attempt == 0 {
			continue
		}
		return nil
	}
	return nil
}

// pickWeComEmail prefers the explicit Contacts "email" field first, falling back to
// "biz_mail" (WeCom Business Mail) only when "email" is empty.
func pickWeComEmail(email, bizMail string) string {
	e := strings.TrimSpace(email)
	if e != "" && strings.Contains(e, "@") {
		return e
	}
	bm := strings.TrimSpace(bizMail)
	if bm != "" && strings.Contains(bm, "@") {
		return bm
	}
	if e != "" {
		return e
	}
	return bm
}

// AuthUserIdentity holds the identity exchanged from cgi-bin/auth/getuserinfo.
type AuthUserIdentity struct {
	UserID     string
	OpenID     string
	UserTicket string
}

// GetAuthUserInfo exchanges a temporary OAuth2 / Web QR code for an enterprise member userid.
func (c *Client) GetAuthUserInfo(ctx context.Context, apiBaseURL, corpID, corpSecret, code string) (*AuthUserIdentity, error) {
	var resp struct {
		ErrCode    int    `json:"errcode"`
		ErrMsg     string `json:"errmsg"`
		UserID     string `json:"userid"`
		UserId2    string `json:"UserId"`
		OpenID     string `json:"openid"`
		OpenId2    string `json:"OpenId"`
		UserTicket string `json:"user_ticket"`
	}
	path := "/cgi-bin/auth/getuserinfo?code=" + url.QueryEscape(strings.TrimSpace(code))
	err := c.getWithToken(ctx, apiBaseURL, corpID, corpSecret, path, func(raw []byte) (int, error) {
		if uErr := json.Unmarshal(raw, &resp); uErr != nil {
			return 0, uErr
		}
		return resp.ErrCode, nil
	})
	if err != nil {
		return nil, err
	}
	if resp.ErrCode != 0 {
		return nil, fmt.Errorf("企业微信身份校验失败 (errcode=%d): %s", resp.ErrCode, resp.ErrMsg)
	}
	uid := strings.TrimSpace(resp.UserID)
	if uid == "" {
		uid = strings.TrimSpace(resp.UserId2)
	}
	oid := strings.TrimSpace(resp.OpenID)
	if oid == "" {
		oid = strings.TrimSpace(resp.OpenId2)
	}
	if uid == "" {
		return nil, errors.New("仅允许本企业内部成员登录（非企业成员无访问权限）")
	}
	return &AuthUserIdentity{
		UserID:     uid,
		OpenID:     oid,
		UserTicket: strings.TrimSpace(resp.UserTicket),
	}, nil
}

// AuthUserSensitiveDetail holds sensitive member profile fields exchanged via user_ticket.
type AuthUserSensitiveDetail struct {
	UserID string
	Email  string
	Avatar string
}

// GetAuthUserDetail exchanges an OAuth2 user_ticket via POST /cgi-bin/auth/getuserdetail
// to retrieve authorized sensitive fields (email, biz_mail, avatar).
func (c *Client) GetAuthUserDetail(
	ctx context.Context,
	apiBaseURL, corpID, corpSecret, userTicket string,
) (*AuthUserSensitiveDetail, error) {
	ticket := strings.TrimSpace(userTicket)
	if ticket == "" {
		return nil, nil
	}
	var resp struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		UserID  string `json:"userid"`
		Email   string `json:"email"`
		BizMail string `json:"biz_mail"`
		Avatar  string `json:"avatar"`
	}
	err := c.postJSONWithToken(
		ctx,
		apiBaseURL,
		corpID,
		corpSecret,
		"/cgi-bin/auth/getuserdetail",
		map[string]string{"user_ticket": ticket},
		func(raw []byte) (int, error) {
			if uErr := json.Unmarshal(raw, &resp); uErr != nil {
				return 0, uErr
			}
			return resp.ErrCode, nil
		},
	)
	if err != nil {
		return nil, err
	}
	if resp.ErrCode != 0 {
		return nil, fmt.Errorf("wecom auth/getuserdetail failed (errcode=%d): %s", resp.ErrCode, resp.ErrMsg)
	}
	return &AuthUserSensitiveDetail{
		UserID: strings.TrimSpace(resp.UserID),
		Email:  pickWeComEmail(resp.Email, resp.BizMail),
		Avatar: strings.TrimSpace(resp.Avatar),
	}, nil
}

// GetMemberDetail fetches a single enterprise member's profile and live department IDs via cgi-bin/user/get.
func (c *Client) GetMemberDetail(ctx context.Context, apiBaseURL, corpID, secret, userID string) (*types.WeComMember, error) {
	var resp struct {
		ErrCode     int     `json:"errcode"`
		ErrMsg      string  `json:"errmsg"`
		UserID      string  `json:"userid"`
		Name        string  `json:"name"`
		Alias       string  `json:"alias"`
		Department  []int64 `json:"department"`
		Email       string  `json:"email"`
		BizMail     string  `json:"biz_mail"`
		Avatar      string  `json:"avatar"`
		ThumbAvatar string  `json:"thumb_avatar"`
		Status      int     `json:"status"`
	}
	path := "/cgi-bin/user/get?userid=" + url.QueryEscape(strings.TrimSpace(userID))
	err := c.getWithToken(ctx, apiBaseURL, corpID, secret, path, func(raw []byte) (int, error) {
		if uErr := json.Unmarshal(raw, &resp); uErr != nil {
			return 0, uErr
		}
		return resp.ErrCode, nil
	})
	if err != nil {
		return nil, err
	}
	if resp.ErrCode != 0 {
		return nil, fmt.Errorf("wecom user/get failed for %s (errcode=%d): %s", userID, resp.ErrCode, resp.ErrMsg)
	}
	email := pickWeComEmail(resp.Email, resp.BizMail)
	avatar := strings.TrimSpace(resp.Avatar)
	if avatar == "" {
		avatar = strings.TrimSpace(resp.ThumbAvatar)
	}
	status := resp.Status
	if status == 0 {
		status = types.WeComMemberStatusActive
	}
	depts := resp.Department
	if depts == nil {
		depts = []int64{}
	}
	uid := strings.TrimSpace(resp.UserID)
	if uid == "" {
		uid = strings.TrimSpace(userID)
	}
	name := strings.TrimSpace(resp.Name)
	if name == "" {
		name = uid
	}
	return &types.WeComMember{
		CorpID:        corpID,
		WeComUserID:   uid,
		Name:          name,
		Alias:         strings.TrimSpace(resp.Alias),
		Avatar:        avatar,
		Email:         email,
		Status:        status,
		DepartmentIDs: types.Int64Slice(depts),
	}, nil
}

// AgentVisibleInfo summarizes cgi-bin/agent/get application metadata and visible scope.
type AgentVisibleInfo struct {
	Name        string
	Close       int
	AllowUsers  []string
	AllowPartys []int64
}

// GetAgentInfo fetches the self-built application info & visible scope via cgi-bin/agent/get.
func (c *Client) GetAgentInfo(ctx context.Context, apiBaseURL, corpID, corpSecret, agentID string) (*AgentVisibleInfo, error) {
	var resp struct {
		ErrCode        int    `json:"errcode"`
		ErrMsg         string `json:"errmsg"`
		Name           string `json:"name"`
		Close          int    `json:"close"`
		AllowUserInfos struct {
			User []struct {
				UserID string `json:"userid"`
			} `json:"user"`
		} `json:"allow_userinfos"`
		AllowPartys struct {
			PartyID []int64 `json:"partyid"`
		} `json:"allow_partys"`
	}
	path := "/cgi-bin/agent/get?agentid=" + url.QueryEscape(strings.TrimSpace(agentID))
	err := c.getWithToken(ctx, apiBaseURL, corpID, corpSecret, path, func(raw []byte) (int, error) {
		if uErr := json.Unmarshal(raw, &resp); uErr != nil {
			return 0, uErr
		}
		return resp.ErrCode, nil
	})
	if err != nil {
		return nil, err
	}
	if resp.ErrCode != 0 {
		return nil, fmt.Errorf("wecom agent/get failed (errcode=%d): %s", resp.ErrCode, resp.ErrMsg)
	}
	info := &AgentVisibleInfo{
		Name:        strings.TrimSpace(resp.Name),
		Close:       resp.Close,
		AllowPartys: resp.AllowPartys.PartyID,
	}
	for _, u := range resp.AllowUserInfos.User {
		if uid := strings.TrimSpace(u.UserID); uid != "" {
			info.AllowUsers = append(info.AllowUsers, uid)
		}
	}
	return info, nil
}

// FetchContactsDirectory pulls all visible departments and members from Enterprise WeChat.
// It uses contactsSecret when configured (for full org-wide name visibility), falling back
// to corpSecret + agent/get visible scope so standard self-built apps work out-of-the-box.
func (c *Client) FetchContactsDirectory(
	ctx context.Context,
	apiBaseURL, corpID, agentID, corpSecret, contactsSecret string,
) ([]*types.WeComDepartment, []*types.WeComMember, string, error) {
	primarySecret := strings.TrimSpace(contactsSecret)
	if primarySecret == "" {
		primarySecret = strings.TrimSpace(corpSecret)
	}
	var warnings []string

	// Also inspect agent visible scope when agentID + corpSecret are available
	var agentInfo *AgentVisibleInfo
	if strings.TrimSpace(agentID) != "" && strings.TrimSpace(corpSecret) != "" {
		if info, err := c.GetAgentInfo(ctx, apiBaseURL, corpID, corpSecret, agentID); err == nil {
			agentInfo = info
		}
	}

	deptMap := make(map[int64]*types.WeComDepartment)

	// 1. Attempt cgi-bin/department/list first
	var listResp struct {
		ErrCode    int `json:"errcode"`
		ErrMsg     string `json:"errmsg"`
		Department []struct {
			ID       int64  `json:"id"`
			Name     string `json:"name"`
			ParentID int64  `json:"parentid"`
			Order    int64  `json:"order"`
		} `json:"department"`
	}
	err := c.getWithToken(ctx, apiBaseURL, corpID, primarySecret, "/cgi-bin/department/list", func(raw []byte) (int, error) {
		if uErr := json.Unmarshal(raw, &listResp); uErr != nil {
			return 0, uErr
		}
		return listResp.ErrCode, nil
	})
	if err == nil && listResp.ErrCode == 0 {
		for _, d := range listResp.Department {
			deptMap[d.ID] = &types.WeComDepartment{
				CorpID:   corpID,
				DeptID:   d.ID,
				ParentID: d.ParentID,
				Name:     strings.TrimSpace(d.Name),
				OrderNum: d.Order,
			}
		}
	} else {
		// Fallback to cgi-bin/department/simplelist
		var simpleResp struct {
			ErrCode      int    `json:"errcode"`
			ErrMsg       string `json:"errmsg"`
			DepartmentID []struct {
				ID       int64 `json:"id"`
				ParentID int64 `json:"parentid"`
				Order    int64 `json:"order"`
			} `json:"department_id"`
		}
		sErr := c.getWithToken(ctx, apiBaseURL, corpID, primarySecret, "/cgi-bin/department/simplelist", func(raw []byte) (int, error) {
			if uErr := json.Unmarshal(raw, &simpleResp); uErr != nil {
				return 0, uErr
			}
			return simpleResp.ErrCode, nil
		})
		if sErr != nil {
			return nil, nil, "", sErr
		}
		if simpleResp.ErrCode != 0 && (agentInfo == nil || (len(agentInfo.AllowPartys) == 0 && len(agentInfo.AllowUsers) == 0)) {
			return nil, nil, "", fmt.Errorf("拉取企业微信部门列表失败 (errcode=%d): %s", simpleResp.ErrCode, simpleResp.ErrMsg)
		}
		for _, d := range simpleResp.DepartmentID {
			deptMap[d.ID] = &types.WeComDepartment{
				CorpID:   corpID,
				DeptID:   d.ID,
				ParentID: d.ParentID,
				OrderNum: d.Order,
			}
		}
	}

	// Ensure any explicitly visible party IDs from agent/get are included
	if agentInfo != nil {
		for _, pid := range agentInfo.AllowPartys {
			if _, exists := deptMap[pid]; !exists {
				deptMap[pid] = &types.WeComDepartment{
					CorpID: corpID,
					DeptID: pid,
				}
			}
		}
	}

	// Backfill missing department names via cgi-bin/department/get?id=...
	unnamedCount := 0
	for _, d := range deptMap {
		if d.Name != "" {
			continue
		}
		var getResp struct {
			ErrCode    int    `json:"errcode"`
			Department struct {
				ID       int64  `json:"id"`
				Name     string `json:"name"`
				ParentID int64  `json:"parentid"`
				Order    int64  `json:"order"`
			} `json:"department"`
		}
		_ = c.getWithToken(ctx, apiBaseURL, corpID, primarySecret, "/cgi-bin/department/get?id="+strconv.FormatInt(d.DeptID, 10), func(raw []byte) (int, error) {
			if uErr := json.Unmarshal(raw, &getResp); uErr != nil {
				return 0, uErr
			}
			return getResp.ErrCode, nil
		})
		if getResp.ErrCode == 0 && strings.TrimSpace(getResp.Department.Name) != "" {
			d.Name = strings.TrimSpace(getResp.Department.Name)
			if d.ParentID == 0 && getResp.Department.ParentID != 0 {
				d.ParentID = getResp.Department.ParentID
			}
		}
		if d.Name == "" {
			unnamedCount++
			d.Name = fmt.Sprintf("部门 #%d", d.DeptID)
		}
	}
	if unnamedCount > 0 {
		warnings = append(warnings, fmt.Sprintf("有 %d 个部门未返回部门名称（可在企微后台为应用开启通讯录组织架构读取权限或填写通讯录同步 Secret）", unnamedCount))
	}

	depts := make([]*types.WeComDepartment, 0, len(deptMap))
	for _, d := range deptMap {
		depts = append(depts, d)
	}
	sort.Slice(depts, func(i, j int) bool { return depts[i].DeptID < depts[j].DeptID })

	// 2. Fetch members across visible departments
	// Compute root departments inside deptMap so fetch_child=1 pulls subtrees in minimal HTTP calls.
	rootDepts := make([]int64, 0)
	for _, d := range depts {
		if d.ParentID == 0 || deptMap[d.ParentID] == nil {
			rootDepts = append(rootDepts, d.DeptID)
		}
	}

	memberMap := make(map[string]*types.WeComMember)
	mergeMember := func(m *types.WeComMember) {
		if m == nil || m.WeComUserID == "" {
			return
		}
		existing, ok := memberMap[m.WeComUserID]
		if !ok {
			memberMap[m.WeComUserID] = m
			return
		}
		if existing.Name == "" || existing.Name == existing.WeComUserID {
			existing.Name = m.Name
		}
		if existing.Email == "" && m.Email != "" {
			existing.Email = m.Email
		}
		if existing.Avatar == "" && m.Avatar != "" {
			existing.Avatar = m.Avatar
		}
		if m.Status != 0 {
			existing.Status = m.Status
		}
		deptSet := make(map[int64]bool, len(existing.DepartmentIDs)+len(m.DepartmentIDs))
		for _, id := range existing.DepartmentIDs {
			deptSet[id] = true
		}
		for _, id := range m.DepartmentIDs {
			deptSet[id] = true
		}
		merged := make([]int64, 0, len(deptSet))
		for id := range deptSet {
			merged = append(merged, id)
		}
		sort.Slice(merged, func(i, j int) bool { return merged[i] < merged[j] })
		existing.DepartmentIDs = types.Int64Slice(merged)
	}

	fetchDeptMembers := func(deptID int64, fetchChild int) bool {
		var uList struct {
			ErrCode  int    `json:"errcode"`
			ErrMsg   string `json:"errmsg"`
			UserList []struct {
				UserID      string  `json:"userid"`
				Name        string  `json:"name"`
				Alias       string  `json:"alias"`
				Department  []int64 `json:"department"`
				Email       string  `json:"email"`
				BizMail     string  `json:"biz_mail"`
				Avatar      string  `json:"avatar"`
				ThumbAvatar string  `json:"thumb_avatar"`
				Status      int     `json:"status"`
			} `json:"userlist"`
		}
		q := fmt.Sprintf("/cgi-bin/user/list?department_id=%d&fetch_child=%d", deptID, fetchChild)
		err := c.getWithToken(ctx, apiBaseURL, corpID, primarySecret, q, func(raw []byte) (int, error) {
			if uErr := json.Unmarshal(raw, &uList); uErr != nil {
				return 0, uErr
			}
			return uList.ErrCode, nil
		})
		if err == nil && uList.ErrCode == 0 {
			for _, u := range uList.UserList {
				uid := strings.TrimSpace(u.UserID)
				if uid == "" {
					continue
				}
				email := pickWeComEmail(u.Email, u.BizMail)
				avatar := strings.TrimSpace(u.Avatar)
				if avatar == "" {
					avatar = strings.TrimSpace(u.ThumbAvatar)
				}
				status := u.Status
				if status == 0 {
					status = types.WeComMemberStatusActive
				}
				dIDs := u.Department
				if len(dIDs) == 0 {
					dIDs = []int64{deptID}
				}
				name := strings.TrimSpace(u.Name)
				if name == "" {
					name = uid
				}
				mergeMember(&types.WeComMember{
					CorpID:        corpID,
					WeComUserID:   uid,
					Name:          name,
					Alias:         strings.TrimSpace(u.Alias),
					Avatar:        avatar,
					Email:         email,
					Status:        status,
					DepartmentIDs: types.Int64Slice(dIDs),
				})
			}
			return true
		}

		// Fallback to cgi-bin/user/simplelist
		var sList struct {
			ErrCode  int `json:"errcode"`
			UserList []struct {
				UserID     string  `json:"userid"`
				Name       string  `json:"name"`
				Department []int64 `json:"department"`
			} `json:"userlist"`
		}
		sq := fmt.Sprintf("/cgi-bin/user/simplelist?department_id=%d&fetch_child=%d", deptID, fetchChild)
		sErr := c.getWithToken(ctx, apiBaseURL, corpID, primarySecret, sq, func(raw []byte) (int, error) {
			if uErr := json.Unmarshal(raw, &sList); uErr != nil {
				return 0, uErr
			}
			return sList.ErrCode, nil
		})
		if sErr == nil && sList.ErrCode == 0 {
			for _, u := range sList.UserList {
				uid := strings.TrimSpace(u.UserID)
				if uid == "" {
					continue
				}
				dIDs := u.Department
				if len(dIDs) == 0 {
					dIDs = []int64{deptID}
				}
				name := strings.TrimSpace(u.Name)
				if name == "" {
					name = uid
				}
				mergeMember(&types.WeComMember{
					CorpID:        corpID,
					WeComUserID:   uid,
					Name:          name,
					Status:        types.WeComMemberStatusActive,
					DepartmentIDs: types.Int64Slice(dIDs),
				})
			}
			return true
		}
		return false
	}

	pulledAny := false
	for _, rootID := range rootDepts {
		if fetchDeptMembers(rootID, 1) {
			pulledAny = true
		}
	}
	if !pulledAny {
		for _, d := range depts {
			fetchDeptMembers(d.DeptID, 0)
		}
	}

	// 3. Also pull standalone visible users from agentInfo.AllowUsers, and backfill email via
	// cgi-bin/user/get whenever department sync fell back to user/simplelist (which omits email).
	detailSecret := primarySecret
	if detailSecret == "" {
		detailSecret = strings.TrimSpace(corpSecret)
	}
	if agentInfo != nil {
		for _, uid := range agentInfo.AllowUsers {
			if existing, exists := memberMap[uid]; exists && existing.Email != "" {
				continue
			}
			if detail, dErr := c.GetMemberDetail(ctx, apiBaseURL, corpID, detailSecret, uid); dErr == nil && detail != nil {
				mergeMember(detail)
			}
		}
	}

	// If members in memberMap lack Email (e.g. user/simplelist fallback), probe cgi-bin/user/get
	// up to 500 members; stop early if the secret clearly does not return emails on active members.
	if detailSecret != "" && len(memberMap) <= 500 {
		probedNoEmail := 0
		foundAnyEmail := false
		for _, m := range memberMap {
			if strings.TrimSpace(m.Email) != "" {
				foundAnyEmail = true
				continue
			}
			if !m.IsAllowedToLogin() {
				continue
			}
			if !foundAnyEmail && probedNoEmail >= 5 {
				break
			}
			detail, dErr := c.GetMemberDetail(ctx, apiBaseURL, corpID, detailSecret, m.WeComUserID)
			if dErr != nil {
				break
			}
			if detail != nil {
				mergeMember(detail)
				if strings.TrimSpace(detail.Email) != "" {
					foundAnyEmail = true
				} else {
					probedNoEmail++
				}
			}
		}
	}

	members := make([]*types.WeComMember, 0, len(memberMap))
	withEmailCount := 0
	for _, m := range memberMap {
		if strings.TrimSpace(m.Email) != "" {
			withEmailCount++
		}
		members = append(members, m)
	}
	if len(members) > 0 && withEmailCount == 0 {
		warnings = append(
			warnings,
			fmt.Sprintf(
				"已拉取 %d 名成员，但企业微信接口均未返回成员邮箱（自建应用默认不返回敏感字段 email；请在企微后台「管理工具 → 通讯录同步」获取并填写「通讯录同步 Secret」，或为应用开启通讯录邮箱读取权限）",
				len(members),
			),
		)
	}
	sort.Slice(members, func(i, j int) bool { return members[i].WeComUserID < members[j].WeComUserID })

	return depts, members, strings.Join(warnings, "；"), nil
}
