#!/usr/bin/env python3
"""
KDKnow Upstream Sync Rebranding Script
======================================
Idempotently sweeps UI locales, embedded product documentation, frontend external doc/cloud
URLs, and non-RAG prompt / built-in agent descriptions after merging upstream WeKnora updates.

Safety guarantees:
- NEVER touches the 7 core RAG retrieval/rewrite/summary/graph prompt files.
- NEVER touches LICENSE, THIRD_PARTY_NOTICES.md, Go module paths, API route paths,
  runtime WEKNORA_* environment variable names, or X-WeKnora-* HTTP headers.
- Preserves TypeScript object keys and import specifiers in frontend i18n files.

Usage:
    python scripts/kdknow_sync_rebrand.py            # Apply rebranding updates
    python scripts/kdknow_sync_rebrand.py --dry-run  # Preview files that would change
"""

import argparse
import glob
import os
import re
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))

PROTECTED_RAG_AND_LICENSE_FILES = {
    os.path.normpath("LICENSE"),
    os.path.normpath("THIRD_PARTY_NOTICES.md"),
    os.path.normpath("config/prompt_templates/context_template.yaml"),
    os.path.normpath("config/prompt_templates/rewrite.yaml"),
    os.path.normpath("config/prompt_templates/generate_questions.yaml"),
    os.path.normpath("config/prompt_templates/generate_summary.yaml"),
    os.path.normpath("config/prompt_templates/generate_kb_description.yaml"),
    os.path.normpath("config/prompt_templates/generate_session_title.yaml"),
    os.path.normpath("config/prompt_templates/keywords_extraction.yaml"),
    os.path.normpath("config/prompt_templates/graph_extraction.yaml"),
}

NON_RAG_PROMPT_FILES = [
    "config/builtin_agents.yaml",
    "config/prompt_templates/agent_system_prompt.yaml",
    "config/prompt_templates/system_prompt.yaml",
    "config/prompt_templates/intent_prompts.yaml",
    "config/prompt_templates/fallback.yaml",
]

TS_TOKEN_RE = re.compile(
    r"(//[^\n]*|/\*[\s\S]*?\*/|'(?:\\.|[^'\\\n])*'|\"(?:\\.|[^\"\\\n])*\"|`(?:\\.|[^`\\])*`)"
)


def write_if_changed(path: str, orig: str, updated: str, dry_run: bool) -> bool:
    if updated == orig:
        return False
    if not dry_run:
        with open(path, "w", encoding="utf-8", newline="\n") as f:
            f.write(updated)
    return True


def replace_in_ts_string(val: str) -> str:
    protected = {}

    def protect(m):
        key = f"__PROT_{len(protected)}__"
        protected[key] = m.group(0)
        return key

    val = re.sub(r"WEKNORA_[A-Z0-9_]*", protect, val)
    val = re.sub(r"X-WeKnora-[A-Za-z0-9-]+", protect, val)
    val = re.sub(r"aud=weknora", protect, val)

    val = val.replace("https://weknora.weixin.qq.com/docs/", "/docs/")
    val = val.replace("https://weknora.weixin.qq.com", "")
    val = val.replace("https://github.com/Tencent/WeKnora", "")
    val = val.replace("https://github.com/tencent/weknora", "")
    val = val.replace("WeKnoraCloud", "KDKnow Cloud")
    val = val.replace("WeKnora Cloud", "KDKnow Cloud")
    val = val.replace("WeKnora", "KDKnow")
    val = val.replace("Weknora", "KDKnow")
    val = val.replace("weknora-app", "kdknow-app")
    val = val.replace("weknora-ui", "kdknow-ui")
    val = val.replace("weknora-docreader", "kdknow-docreader")
    val = val.replace("weknora/images", "kdknow/images")
    val = val.replace("/weknora/embed-events", "/kdknow/embed-events")
    val = val.replace("@lyingbug/weknora", "kdknow-skill")
    val = val.replace("lyingbug/weknora", "kdknow-skill")
    val = re.sub(r"(如\s*|e\.g\.\s*|예:\s*|例:\s*|напр\.\s*)weknora\b", r"\1kdknow", val)
    val = re.sub(r"\bweknora\b", "kdknow", val)

    for k, orig in protected.items():
        val = val.replace(k, orig)
    return val


def process_ts_locale_source(src: str) -> str:
    out = []
    last = 0
    for m in TS_TOKEN_RE.finditer(src):
        start, end = m.span()
        tok = m.group(0)
        out.append(src[last:start])
        if tok.startswith("//") or tok.startswith("/*"):
            out.append(tok)
        else:
            after = src[end : end + 20]
            line_start = src.rfind("\n", 0, start) + 1
            before_on_line = src[line_start:start]
            is_obj_key = bool(re.match(r"^\s*:", after)) and not bool(
                re.search(r"\?\s*$", before_on_line)
            )
            is_import = bool(re.search(r"\b(import|from)\s+$", before_on_line))
            if is_obj_key or is_import:
                out.append(tok)
            else:
                out.append(replace_in_ts_string(tok))
        last = end
    out.append(src[last:])
    return "".join(out)


def sweep_locales(dry_run: bool) -> list[str]:
    pattern = os.path.join(ROOT, "frontend", "src", "i18n", "locales", "**", "*.ts")
    changed = []
    for fp in sorted(glob.glob(pattern, recursive=True)):
        with open(fp, "r", encoding="utf-8") as f:
            orig = f.read()
        updated = process_ts_locale_source(orig)
        if write_if_changed(fp, orig, updated, dry_run):
            changed.append(os.path.relpath(fp, ROOT))
    return changed


def sweep_frontend_url_constants(dry_run: bool) -> list[str]:
    targets = [
        (
            os.path.join(ROOT, "frontend", "src", "utils", "docsUrl.ts"),
            re.compile(r"(DOCS_BASE_URL\s*=\s*)['\"][^'\"]+['\"]"),
            r"\1''",
        ),
        (
            os.path.join(ROOT, "frontend", "src", "utils", "weknoraCloudModels.ts"),
            re.compile(r"(WEKNORA_CLOUD_BASE_URL\s*=\s*)['\"][^'\"]+['\"]"),
            r"\1''",
        ),
    ]
    changed = []
    for fp, regex, repl in targets:
        if not os.path.exists(fp):
            continue
        with open(fp, "r", encoding="utf-8") as f:
            orig = f.read()
        updated = regex.sub(repl, orig)
        if write_if_changed(fp, orig, updated, dry_run):
            changed.append(os.path.relpath(fp, ROOT))
    return changed


def sweep_product_docs(dry_run: bool) -> list[str]:
    docs_root = os.path.join(ROOT, "website-docs")
    md_files: list[str] = []
    if os.path.isdir(docs_root):
        for entry in sorted(os.listdir(docs_root)):
            # Match embedded numbered documentation sections (01-*, 02-*, ..., future 08-*, etc.)
            if re.match(r"^\d{2}-", entry):
                md_files.extend(sorted(glob.glob(os.path.join(docs_root, entry, "*.md"))))
    changed = []
    for fp in md_files:
        with open(fp, "r", encoding="utf-8") as f:
            orig = f.read()

        protected = {}

        def protect(m):
            k = f"__P_{len(protected)}__"
            protected[k] = m.group(0)
            return k

        txt = orig
        txt = re.sub(r"\{#[^}\s]+\}", protect, txt)
        txt = re.sub(r"WEKNORA_[A-Z0-9_]*", protect, txt)
        txt = re.sub(r"github\.com/Tencent/WeKnora[^\s\)\"']*", protect, txt)
        txt = re.sub(
            r"/api/v1/[^\s\)\"'`]*weknora[^\s\)\"'`]*",
            protect,
            txt,
            flags=re.IGNORECASE,
        )
        txt = re.sub(
            r"\]\((?!https?://weknora\.weixin\.qq\.com)[^)\s]*weknora[^)\s]*\)",
            protect,
            txt,
            flags=re.IGNORECASE,
        )
        txt = re.sub(r"X-WeKnora-[A-Za-z0-9-]+", protect, txt)

        txt = txt.replace("https://weknora.weixin.qq.com/docs/", "/docs/")
        txt = txt.replace("https://weknora.weixin.qq.com", "")
        txt = txt.replace("WeKnoraCloud", "KDKnow Cloud")
        txt = txt.replace("WeKnora Cloud", "KDKnow Cloud")
        txt = txt.replace("WeKnora", "KDKnow")
        txt = txt.replace("Weknora", "KDKnow")

        for k, v in protected.items():
            txt = txt.replace(k, v)

        if write_if_changed(fp, orig, txt, dry_run):
            changed.append(os.path.relpath(fp, ROOT))
    return changed


def sweep_non_rag_prompts(dry_run: bool) -> list[str]:
    allowed_tokens = [
        "builtin-weknora-assistant",
        "weknora_assistant",
        "search_weknora_docs",
        "read_weknora_doc",
        ".weknora/requirements.json",
        "WEKNORA_SKILL_DIR",
    ]
    changed = []
    for rel in NON_RAG_PROMPT_FILES:
        norm_rel = os.path.normpath(rel)
        if norm_rel in PROTECTED_RAG_AND_LICENSE_FILES:
            raise RuntimeError(f"Refusing to touch protected file: {rel}")
        fp = os.path.join(ROOT, norm_rel)
        if not os.path.exists(fp):
            continue
        with open(fp, "r", encoding="utf-8") as f:
            orig = f.read()

        out_lines = []
        for line in orig.splitlines(keepends=True):
            if line.lstrip().startswith("#"):
                out_lines.append(line)
                continue
            protected = {}
            tmp = line
            for idx, tok in enumerate(allowed_tokens):
                placeholder = f"__ALLOW_{idx}__"
                if tok in tmp:
                    protected[placeholder] = tok
                    tmp = tmp.replace(tok, placeholder)
            tmp = re.sub(r"WEKNORA_[A-Z0-9_]*", lambda m: protected.setdefault(f"__ENV_{len(protected)}__", m.group(0)) and [k for k, v in protected.items() if v == m.group(0)][0], tmp)

            tmp = re.sub(r",\s*developed by Tencent", "", tmp, flags=re.IGNORECASE)
            tmp = re.sub(r"\s+developed by Tencent", "", tmp, flags=re.IGNORECASE)
            tmp = tmp.replace("由腾讯开发的", "").replace("腾讯开发的", "")
            tmp = tmp.replace("WeKnoraCloud", "KDKnow Cloud")
            tmp = tmp.replace("WeKnora Cloud", "KDKnow Cloud")
            tmp = tmp.replace("WeKnora", "KDKnow")
            tmp = tmp.replace("Weknora", "KDKnow")

            for k, v in protected.items():
                tmp = tmp.replace(k, v)
            out_lines.append(tmp)

        updated = "".join(out_lines)
        if write_if_changed(fp, orig, updated, dry_run):
            changed.append(os.path.relpath(fp, ROOT))
    return changed


def main() -> int:
    parser = argparse.ArgumentParser(description="KDKnow upstream merge rebranding sweep")
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="Report files that need rebranding without modifying them",
    )
    args = parser.parse_args()

    mode_label = "DRY-RUN" if args.dry_run else "APPLY"
    print(f"[{mode_label}] Running KDKnow rebranding sweep in {ROOT} ...")

    c_locales = sweep_locales(args.dry_run)
    c_urls = sweep_frontend_url_constants(args.dry_run)
    c_docs = sweep_product_docs(args.dry_run)
    c_prompts = sweep_non_rag_prompts(args.dry_run)

    total = len(c_locales) + len(c_urls) + len(c_docs) + len(c_prompts)
    print(f"  - Frontend i18n locale files:   {len(c_locales)} file(s)")
    print(f"  - Frontend URL constant files:  {len(c_urls)} file(s)")
    print(f"  - Embedded website-docs/*.md:   {len(c_docs)} file(s)")
    print(f"  - Non-RAG prompt/agent YAMLs:   {len(c_prompts)} file(s)")

    for rel in c_locales + c_urls + c_docs + c_prompts:
        print(f"    * {rel}")

    if args.dry_run and total > 0:
        print(f"\nFound {total} file(s) requiring KDKnow rebranding. Run without --dry-run to update.")
        return 1

    print(f"\nDone ({total} file(s) {'would be ' if args.dry_run else ''}updated).")
    return 0


if __name__ == "__main__":
    sys.exit(main())
