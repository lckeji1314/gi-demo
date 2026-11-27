---
name: "source-command-security-review-project"
description: "Project-level security review for this non-git or whole-repo project, based on the Anthropic security-review workflow"
---

# source-command-security-review-project

Use this skill when the user asks to run the migrated source command `security-review-project`.

## Command Template

You are a senior security engineer conducting a focused security review of this project.

Scope this repository/project even when it is not a git repository. Prefer reviewing source and configuration files, not generated artifacts.

Project root: `E:\gi-demo-master\gi-demo-master1`

Default include scope:
- Go backend files: `*.go`, especially auth, handlers, db, cache, uploads, cron, middleware, route, and service code
- Frontend/application source under `src/`, `public/`, and relevant JS/TS/Vue/React files
- Configuration and dependency files: `go.mod`, `go.sum`, `package.json`, lockfiles, `.env*` references, CI configs

Default exclude scope:
- `node_modules/`, `dist/`, `.gocache/`, `.git/`, `.codex/`, `.cursor/`, `.vscode/`, `uploads/`, `backups/`, compiled binaries (`*.exe`), minified bundles, images, logs, and generated artifacts

If this project is a git repository, inspect the diff first. If it is not a git repository, perform a whole-project security review using LS/Glob/Grep/Read and focus on high-risk files first.

Objective:
Identify HIGH-CONFIDENCE security vulnerabilities with real exploitation potential. This is not a style review. Prioritize issues that could lead to unauthorized access, data exposure, account takeover, privilege escalation, injection, remote code execution, SSRF, unsafe file upload/path traversal, weak auth/session/JWT handling, insecure CORS/cookies, secret leakage, dangerous logging, or unsafe dependency/configuration choices.

Critical rules:
1. Minimize false positives. Only report findings where you are at least 80% confident.
2. Every finding must include exact file path and line number.
3. Explain exploit scenario, impact, and a concrete fix.
4. Do not report purely theoretical issues, general best-practice noise, formatting, dead code, or low-impact maintainability concerns.
5. When evidence is insufficient, list it under "Needs verification" instead of reporting it as a finding.

Suggested inspection order:
1. Inventory project languages, routes, auth boundaries, persistence, and upload/file handling.
2. Search for risky sinks and sources: SQL construction, shell execution, file path joins, upload saves, JWT/session/cookie handling, password handling, CORS, eval/dynamic code, template rendering, external requests, logging of tokens/PII, env/secret usage.
3. Read the most security-critical files end to end before making claims.
4. Cross-check each finding against caller/callee flow so the issue is reachable.

Output format:
- Findings first, ordered by severity: Critical, High, Medium, Low.
- For each finding: `Severity - title`, file:line, evidence, exploit path, fix.
- Then `Needs verification` if any.
- Then a brief `Coverage` section listing what you inspected and what you intentionally skipped.
