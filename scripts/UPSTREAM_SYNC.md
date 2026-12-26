# KDKnow 上游 WeKnora 升级同步指南

本项目在改造企业微信扫码登录、组织架构动态同步、智能体/知识库范围权限以及 `KDKnow` 品牌替换时，已做如下**低冲突解耦设计**：

1. **数据库迁移序号零占用**：企微与范围权限的 6 张自定义表及 `users` 扩展列由 `internal/database/kdknow_schema.go`（`database.EnsureKDKnowSchema`）在应用启动时**幂等自动初始化**，不占用 `migrations/versioned/`（PostgreSQL）与 `migrations/sqlite/`（SQLite）的任何递增序号，避免与上游新迁移文件撞车。
2. **底层包名与协议不变**：保留 `github.com/Tencent/WeKnora` Go Module 路径、7 个核心 RAG 检索提示词与 `LICENSE` / `THIRD_PARTY_NOTICES.md`，95% 以上的上游后端改动可直接自动合并。
3. **一键品牌清洗与升级审计**：通过 `scripts/kdknow_sync_rebrand.py` 与 `scripts/kdknow_audit.py` 自动清洗上游新增文案中的 `WeKnora` 字样及外链并校验完整性。

---

## 一、首次仓库双远端初始化

```bash
# 1. 将官方 WeKnora 仓库重命名为 upstream，并解除 main 对官方仓库的默认跟踪（防止误 push/pull）
git remote rename origin upstream
git branch --unset-upstream main

# 2. 添加您自己的私有 Git 仓库作为 origin
git remote add origin <您的私有仓库地址>

# 3. 提交并推送基准分支
git add -A
git commit -m "feat: KDKnow rebranding, WeCom QR auth, directory sync & unified resource scopes"
git push -u origin main
```

---

## 二、日常同步上游新版本标准流程（SOP）

建议跟进上游稳定 Release Tag（例如 `v0.x.y`），按以下 4 步执行：

### 第 1 步：拉取上游并创建升级分支
```bash
git fetch upstream --tags
git checkout -b sync/weknora-v0.x.y main
git merge v0.x.y   # 或 git merge upstream/main
```

### 第 2 步：解决少量文本冲突（如有）
- 若冲突发生在 `frontend/src/i18n/locales/**` 或 `website-docs/**`，可直接采纳上游最新词条（`git checkout --theirs <file>`，**注意保留 `frontend/src/i18n/locales/domains.ts` 中的 `wecom` 注册**），下一步脚本会自动把新词条里的 `WeKnora` 重刷为 `KDKnow`。
- 若冲突发生在 `Login.vue`、`SystemSettings.vue`、`AgentEditorModal.vue`、`KnowledgeBaseEditorModal.vue` 或 `container.go`，保留企微登录卡片、`WeComScopePicker` 以及 `EnsureKDKnowSchema` / `SetWeComService` / `SetResourceAccessService` 注入调用即可。

### 第 3 步：一键重刷品牌词
```bash
# 预览上游新引入的需要替换为 KDKnow 的文件
python scripts/kdknow_sync_rebrand.py --dry-run

# 执行幂等替换（自动保护 7 个核心 RAG 提示词、开源协议及 WEKNORA_* 环境变量）
python scripts/kdknow_sync_rebrand.py
```

### 第 4 步：一键运行升级审计与构建验证
```bash
# 运行静态审计 + 前端多语言对齐 + TypeScript 类型检查
python scripts/kdknow_audit.py --frontend

# 构建前端产物与后端二进制验证
cd frontend && npm run build-with-types && cd ..
go test ./internal/database -run TestEnsureKDKnowSchema
go test ./internal/application/service -run "TestWeCom|TestResourceScope"
go build ./cmd/server
```

全部通过后提交合并分支并合入 `main` 即可。

---

## 三、容器化部署升级特别注意事项（重要）

1. **切勿直接 `docker compose pull` 覆盖 `app` / `frontend`**：上游发行说明中的 `docker compose pull` 会从官方仓库拉取原版 `wechatopenai/weknora-app` 与 `wechatopenai/weknora-ui` 镜像，导致 KDKnow 品牌与企业微信功能被覆盖。升级部署时，`app` 和 `frontend` **必须基于合并后的本仓源码重新构建镜像**（如 `docker compose build app frontend` 或推送至您的私有镜像仓库），仅 `docreader`、`postgres`、`redis` 等基础组件可直接拉取官方镜像。
2. **固定保留 `SYSTEM_AES_KEY`**：`v0.9.3+` 强制校验已配置的 `SYSTEM_AES_KEY` 必须可解码为 32 字节密钥；同时企业微信后台保存的加密 `CorpSecret` / `ContactsSecret` 依赖该密钥解密，升级前后请保持不变。

