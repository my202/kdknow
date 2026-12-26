#!/usr/bin/env python3
"""
KDKnow Upgrade & Integrity Audit Script
=======================================
Verifies KDKnow's brand isolation, RAG prompt/license protection, decoupled idempotent
DB schema parity, WeCom & resource scope Go interfaces, and optional frontend checks.

Usage:
    python scripts/kdknow_audit.py             # Fast static & structural audit (<2s)
    python scripts/kdknow_audit.py --frontend  # Also run npm run check-i18n & type-check
"""

import argparse
import os
import re
import subprocess
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))


def fail(msg: str) -> None:
    print(f"\n[FAIL] {msg}", file=sys.stderr)
    sys.exit(1)


def extract_sql_tables(ddl_text: str) -> dict[str, list[str]]:
    text = re.sub(r"--[^\n]*", "", ddl_text)
    tables: dict[str, list[str]] = {}
    for m in re.finditer(
        r"CREATE\s+TABLE\s+IF\s+NOT\s+EXISTS\s+(\w+)\s*\((.*?)\);", text, re.S | re.I
    ):
        tname = m.group(1).lower()
        body = m.group(2)
        cols = []
        for raw_line in body.splitlines():
            line = raw_line.strip().rstrip(",")
            if not line:
                continue
            upper = line.upper()
            if upper.startswith(("PRIMARY KEY", "UNIQUE", "CONSTRAINT", "FOREIGN KEY", "CHECK")):
                continue
            col = line.split()[0].strip('"').strip("`").lower()
            cols.append(col)
        tables[tname] = cols
    return tables


def check_migrations_and_kdknow_schema() -> None:
    print("=== 1. Checking Decoupled Migrations & KDKnow Idempotent Schema Parity ===")
    for sub in ("versioned", "sqlite"):
        mdir = os.path.join(ROOT, "migrations", sub)
        seen_versions: dict[str, str] = {}
        for fn in sorted(os.listdir(mdir)):
            if not fn.endswith(".up.sql"):
                continue
            if "wecom" in fn.lower() or "kdknow" in fn.lower() or "resource_scope" in fn.lower():
                fail(
                    f"Custom migration file {sub}/{fn} found in migrations/! "
                    "Keep KDKnow schema in internal/database/kdknow_schema.go to avoid upstream sequence collisions."
                )
            ver = fn.split("_", 1)[0]
            if ver in seen_versions:
                fail(
                    f"Duplicate migration version {ver} in migrations/{sub}: "
                    f"{seen_versions[ver]} vs {fn}"
                )
            seen_versions[ver] = fn
        print(f"  - migrations/{sub}: {len(seen_versions)} sequential upstream migrations, 0 version collisions")

    schema_go = os.path.join(ROOT, "internal", "database", "kdknow_schema.go")
    if not os.path.exists(schema_go):
        fail("Missing internal/database/kdknow_schema.go")
    src = open(schema_go, encoding="utf-8").read()

    pg_m = re.search(r"const\s+kdknowPostgresSchemaDDL\s*=\s*`(.*?)`", src, re.S)
    sq_m = re.search(r"const\s+kdknowSQLiteSchemaDDL\s*=\s*`(.*?)`", src, re.S)
    if not pg_m or not sq_m:
        fail("Could not extract kdknowPostgresSchemaDDL / kdknowSQLiteSchemaDDL from kdknow_schema.go")

    pg_tables = extract_sql_tables(pg_m.group(1))
    sq_tables = extract_sql_tables(sq_m.group(1))
    if pg_tables != sq_tables:
        fail(f"PostgreSQL vs SQLite KDKnow table mismatch!\nPG: {pg_tables}\nSQ: {sq_tables}")

    expected_tables = {
        "wecom_auth_settings",
        "wecom_departments",
        "wecom_members",
        "wecom_role_rules",
        "resource_access_scopes",
        "resource_access_targets",
    }
    if set(pg_tables.keys()) != expected_tables:
        fail(f"Unexpected KDKnow custom tables: {set(pg_tables.keys())} != {expected_tables}")

    pg_alters = [
        m.group(1).lower()
        for m in re.finditer(
            r"ALTER\s+TABLE\s+users\s+ADD\s+COLUMN\s+IF\s+NOT\s+EXISTS\s+(\w+)",
            pg_m.group(1),
            re.I,
        )
    ]
    sq_alters = [
        m.group(1).lower()
        for m in re.finditer(r'table:\s*"users",\s*col:\s*"(\w+)"', src)
    ]
    if pg_alters != ["wecom_user_id", "wecom_corp_id"] or pg_alters != sq_alters:
        fail(f"users table column extension mismatch: PG={pg_alters}, SQLite={sq_alters}")

    container_go = open(
        os.path.join(ROOT, "internal", "container", "container.go"), encoding="utf-8"
    ).read()
    if "database.EnsureKDKnowSchema(" not in container_go:
        fail("database.EnsureKDKnowSchema is not wired into internal/container/container.go")

    print(
        f"PASS: Decoupled KDKnow schema verified (1:1 parity across {len(pg_tables)} tables & users columns)!"
    )


def check_protected_rag_prompts_and_licenses() -> None:
    print("\n=== 2. Checking Protected RAG Prompts & Open-Source License Files ===")
    protected_files = [
        "LICENSE",
        "THIRD_PARTY_NOTICES.md",
        "config/prompt_templates/context_template.yaml",
        "config/prompt_templates/rewrite.yaml",
        "config/prompt_templates/generate_questions.yaml",
        "config/prompt_templates/generate_summary.yaml",
        "config/prompt_templates/generate_kb_description.yaml",
        "config/prompt_templates/generate_session_title.yaml",
        "config/prompt_templates/keywords_extraction.yaml",
        "config/prompt_templates/graph_extraction.yaml",
    ]
    for rel in protected_files:
        fp = os.path.join(ROOT, rel)
        if not os.path.exists(fp):
            fail(f"Protected file missing: {rel}")
        content = open(fp, encoding="utf-8").read()
        if "kdknow" in content.lower():
            fail(f"Protected file {rel} contains 'KDKnow' mutation!")

    # Also check git diff against upstream/main if upstream remote is configured
    remotes = subprocess.run(
        ["git", "-C", ROOT, "remote"], capture_output=True, text=True
    ).stdout.splitlines()
    compare_ref = None
    if "upstream" in remotes:
        chk = subprocess.run(
            ["git", "-C", ROOT, "rev-parse", "--verify", "upstream/main"],
            capture_output=True,
            text=True,
        )
        if chk.returncode == 0:
            compare_ref = "upstream/main"

    for rel in ("LICENSE", "THIRD_PARTY_NOTICES.md"):
        args = ["git", "-C", ROOT, "diff", "--name-only"]
        if compare_ref:
            args.append(compare_ref)
        args.extend(["--", rel])
        res = subprocess.run(args, capture_output=True, text=True)
        if res.stdout.strip():
            fail(f"Open-source license file was modified: {rel}")

    print(f"PASS: All {len(protected_files)} protected RAG prompt & license files are intact!")


def check_backend_prompt_leaks() -> None:
    print("\n=== 3. Checking Backend Prompts & Built-in Agents for Brand Leaks ===")
    prompt_files = [
        "config/builtin_agents.yaml",
        "config/prompt_templates/agent_system_prompt.yaml",
        "config/prompt_templates/system_prompt.yaml",
        "config/prompt_templates/intent_prompts.yaml",
        "config/prompt_templates/fallback.yaml",
    ]
    allowed_prompt_tokens = {
        "builtin-weknora-assistant",
        "weknora_assistant",
        "search_weknora_docs",
        "read_weknora_doc",
        ".weknora/requirements.json",
        "WEKNORA_SKILL_DIR",
    }
    leaks = []
    for rel in prompt_files:
        full = os.path.join(ROOT, rel)
        if not os.path.exists(full):
            continue
        for idx, line in enumerate(open(full, encoding="utf-8"), 1):
            stripped = line.strip()
            if stripped.startswith("#"):
                continue
            if "developed by tencent" in line.lower():
                leaks.append(f"{rel}:{idx}: {stripped}")
            if "weknora" in line.lower():
                cleaned = line
                for tok in allowed_prompt_tokens:
                    cleaned = cleaned.replace(tok, "")
                if "weknora" in cleaned.lower():
                    leaks.append(f"{rel}:{idx}: {stripped}")
    if leaks:
        fail(
            "Prompt brand leaks found (run `python scripts/kdknow_sync_rebrand.py`):\n"
            + "\n".join(leaks)
        )
    print("PASS: Zero WeKnora / 'developed by Tencent' leaks in backend prompts & builtin_agents.yaml!")


def check_frontend_leaks_and_wecom_modules() -> None:
    print("\n=== 4. Checking Frontend Brand/Link Leaks & WeCom Modules ===")
    fe_leaks = []
    forbidden_urls = [
        "github.com/tencent/weknora",
        "weknora.weixin.qq.com",
        "chromewebstore.google.com/detail/weknora",
    ]
    for dirpath, _, filenames in os.walk(os.path.join(ROOT, "frontend", "src")):
        for fn in filenames:
            if not fn.endswith((".vue", ".ts")) or fn.endswith(".test.ts"):
                continue
            full = os.path.join(dirpath, fn)
            rel = os.path.relpath(full, ROOT)
            low = open(full, encoding="utf-8").read().lower()
            for u in forbidden_urls:
                if u in low:
                    fe_leaks.append(f"URL leak in {rel}: {u}")
    if fe_leaks:
        fail(
            "Frontend external WeKnora URL leaks (run `python scripts/kdknow_sync_rebrand.py`):\n"
            + "\n".join(fe_leaks)
        )

    required_fe_files = [
        "frontend/public/favicon.ico",
        "frontend/src/assets/img/kdknow-logo.png",
        "frontend/src/assets/img/kdknow-login-logo.png",
        "frontend/src/api/wecom/index.ts",
        "frontend/src/views/system/WeComAuthSettings.vue",
        "frontend/src/components/WeComScopePicker.vue",
        "frontend/src/i18n/locales/zh-CN/wecom.ts",
        "frontend/src/i18n/locales/zh-TW/wecom.ts",
        "frontend/src/i18n/locales/en-US/wecom.ts",
        "frontend/src/i18n/locales/ja-JP/wecom.ts",
        "frontend/src/i18n/locales/ko-KR/wecom.ts",
        "frontend/src/i18n/locales/ru-RU/wecom.ts",
    ]
    for rel in required_fe_files:
        if not os.path.exists(os.path.join(ROOT, rel)):
            fail(f"Required KDKnow/WeCom frontend file missing: {rel}")

    print("PASS: Zero external WeKnora URLs in frontend/src and all KDKnow/WeCom UI modules intact!")


def strip_go_comments_and_literals(src: str) -> str:
    out = []
    i, n = 0, len(src)
    while i < n:
        ch = src[i]
        if ch == "/" and i + 1 < n and src[i + 1] == "/":
            i += 2
            while i < n and src[i] != "\n":
                i += 1
        elif ch == "/" and i + 1 < n and src[i + 1] == "*":
            i += 2
            while i + 1 < n and not (src[i] == "*" and src[i + 1] == "/"):
                if src[i] == "\n":
                    out.append("\n")
                i += 1
            i += 2
        elif ch == "`":
            out.append('""')
            i += 1
            while i < n and src[i] != "`":
                if src[i] == "\n":
                    out.append("\n")
                i += 1
            i += 1
        elif ch == '"':
            out.append('""')
            i += 1
            while i < n and src[i] != '"':
                i += 2 if src[i] == "\\" else 1
            i += 1
        elif ch == "'":
            out.append("''")
            i += 1
            while i < n and src[i] != "'":
                i += 2 if src[i] == "\\" else 1
            i += 1
        else:
            out.append(ch)
            i += 1
    return "".join(out)


def check_go_interfaces_and_files() -> None:
    print("\n=== 5. Auditing Go Interfaces & Modified/KDKnow Go Files ===")

    def extract_interface_methods(path: str, iface_name: str) -> set[str]:
        txt = open(path, encoding="utf-8").read()
        m = re.search(rf"type\s+{iface_name}\s+interface\s*\{{(.*?)\}}", txt, re.S)
        if not m:
            fail(f"Interface {iface_name} not found in {path}")
        methods = set()
        for line in m.group(1).splitlines():
            line = re.sub(r"//.*", "", line).strip()
            mm = re.match(r"^(\w+)\s*\(", line)
            if mm:
                methods.add(mm.group(1))
        return methods

    def extract_receiver_methods(path: str, struct_name: str) -> set[str]:
        txt = open(path, encoding="utf-8").read()
        return set(re.findall(rf"func\s+\(\w*\s*\*?{struct_name}\)\s+(\w+)\s*\(", txt))

    checks = [
        (
            "internal/types/interfaces/wecom.go",
            "WeComRepository",
            "internal/application/repository/wecom.go",
            "wecomRepository",
        ),
        (
            "internal/types/interfaces/wecom.go",
            "WeComService",
            "internal/application/service/wecom_service.go",
            "wecomService",
        ),
        (
            "internal/types/interfaces/resource_scope.go",
            "ResourceScopeRepository",
            "internal/application/repository/resource_scope.go",
            "resourceScopeRepository",
        ),
        (
            "internal/types/interfaces/resource_scope.go",
            "ResourceAccessService",
            "internal/application/service/resource_scope.go",
            "resourceAccessService",
        ),
    ]
    for iface_file, iface_name, impl_file, struct_name in checks:
        req_m = extract_interface_methods(os.path.join(ROOT, iface_file), iface_name)
        got_m = extract_receiver_methods(os.path.join(ROOT, impl_file), struct_name)
        missing = req_m - got_m
        if missing:
            fail(f"{struct_name} missing methods for {iface_name}: {missing}")
        print(f"  - {struct_name} implements all {len(req_m)} methods of {iface_name}")

    kdknow_core_go = {
        "internal/database/kdknow_schema.go",
        "internal/database/kdknow_schema_test.go",
        "internal/types/wecom.go",
        "internal/types/resource_scope.go",
        "internal/types/interfaces/wecom.go",
        "internal/types/interfaces/resource_scope.go",
        "internal/application/repository/wecom.go",
        "internal/application/repository/resource_scope.go",
        "internal/infrastructure/wecom/client.go",
        "internal/application/service/wecom_service.go",
        "internal/application/service/resource_scope.go",
        "internal/application/service/wecom_and_scope_test.go",
        "internal/handler/wecom_admin.go",
        "internal/handler/resource_scope.go",
        "internal/container/container.go",
    }
    res = subprocess.run(
        ["git", "-C", ROOT, "status", "--porcelain"], capture_output=True, text=True
    )
    for line in res.stdout.splitlines():
        p = line[3:].strip().strip('"')
        if " -> " in p:
            p = p.split(" -> ", 1)[1]
        if p.endswith(".go") and os.path.exists(os.path.join(ROOT, p)):
            kdknow_core_go.add(p)

    # Also include all Go files modified relative to upstream/main when committed
    mb = subprocess.run(
        ["git", "-C", ROOT, "merge-base", "HEAD", "upstream/main"],
        capture_output=True,
        text=True,
    )
    if mb.returncode == 0 and mb.stdout.strip():
        diff_go = subprocess.run(
            ["git", "-C", ROOT, "diff", "--name-only", mb.stdout.strip(), "HEAD", "--", "*.go"],
            capture_output=True,
            text=True,
        )
        for p in diff_go.stdout.splitlines():
            p = p.strip()
            if p.endswith(".go") and os.path.exists(os.path.join(ROOT, p)):
                kdknow_core_go.add(p)

    for rel in sorted(kdknow_core_go):
        full = os.path.join(ROOT, rel)
        if not os.path.exists(full):
            fail(f"Expected KDKnow Go file missing: {rel}")
        src = open(full, encoding="utf-8").read()
        stripped = strip_go_comments_and_literals(src)
        if stripped.count("{") != stripped.count("}"):
            fail(f"Unbalanced braces in {rel}")
        if stripped.count("(") != stripped.count(")"):
            fail(f"Unbalanced parens in {rel}")
        if stripped.count("[") != stripped.count("]"):
            fail(f"Unbalanced brackets in {rel}")

        m_raw = re.search(r"import\s*\((.*?)\)", src, re.S)
        if m_raw:
            body_after_raw = stripped[stripped.find(")") + 1 :]
            for raw_line in m_raw.group(1).splitlines():
                raw_line = re.sub(r"//.*", "", raw_line).strip()
                if not raw_line:
                    continue
                mm = re.match(r'^(?:(\w+|_|\.)\s+)?"([^"]+)"$', raw_line)
                if not mm:
                    continue
                alias, pkg_path = mm.group(1), mm.group(2)
                if alias in ("_", "."):
                    continue
                last_seg = pkg_path.split("/")[-1]
                if re.match(r"^v\d+$", last_seg):
                    last_seg = pkg_path.split("/")[-2]
                if "." in last_seg:
                    last_seg = last_seg.split(".")[0]
                candidates = (
                    {alias}
                    if alias
                    else {last_seg, last_seg.replace("go-", ""), "apperrors", "stderrors"}
                )
                used = any(
                    re.search(rf"\b{re.escape(c)}\.", body_after_raw) for c in candidates if c
                )
                if not used:
                    fail(f"Potentially unused import {pkg_path} (alias={alias}) in {rel}")

    print(f"PASS: Audited {len(kdknow_core_go)} Go files (braces, parens, imports, interfaces)!")


def run_frontend_checks() -> None:
    print("\n=== 6. Running Frontend i18n & TypeScript Checks ===")
    fe_dir = os.path.join(ROOT, "frontend")
    npm_cmd = "npm.cmd" if os.name == "nt" else "npm"
    for script in ("check-i18n", "type-check"):
        print(f"  -> Running `{npm_cmd} run {script}` ...")
        res = subprocess.run([npm_cmd, "run", script], cwd=fe_dir)
        if res.returncode != 0:
            fail(f"`npm run {script}` failed with exit code {res.returncode}")
    print("PASS: Frontend i18n audit & TypeScript type-check passed!")


def main() -> int:
    parser = argparse.ArgumentParser(description="KDKnow upgrade & integrity audit")
    parser.add_argument(
        "--frontend",
        action="store_true",
        help="Also run `npm run check-i18n` and `npm run type-check` in frontend/",
    )
    args = parser.parse_args()

    check_migrations_and_kdknow_schema()
    check_protected_rag_prompts_and_licenses()
    check_backend_prompt_leaks()
    check_frontend_leaks_and_wecom_modules()
    check_go_interfaces_and_files()
    if args.frontend:
        run_frontend_checks()

    print("\nALL KDKNOW AUDIT CHECKS PASSED!")
    return 0


if __name__ == "__main__":
    sys.exit(main())
