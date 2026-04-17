# Gap Analysis: User Stories vs Implementation

Tested against fresh build on 2026-04-17. API tests: 34/34 pass. All 5 pages render.

## Status Key
- **PASS** — API + UI both work
- **API ONLY** — backend works but UI is missing or incomplete
- **NOT IMPL** — feature not built
- **BLOCKED** — requires external dependency (sidecar, model provider)

---

## US-1: Authentication & Session Management

| Story | Status | Gap |
|-------|--------|-----|
| US-1.1 Login | **PASS** | Works end-to-end |
| US-1.2 Session persists | **PASS** | Cookie survives refresh |
| US-1.3 Logout | **PASS** | Keycloak SSO session killed, credentials required to re-login |
| US-1.4 Session expiry | **API ONLY** | 15min expiry works, but no graceful redirect — user sees raw 401 JSON |
| US-1.5 Cross-user isolation | **PASS** | Verified |

**Phase mapping:** Phase 1 (complete). Session expiry UX → Phase 4 polish.

## US-2: Chat Core Workflow

| Story | Status | Gap |
|-------|--------|-----|
| US-2.1 New conversation | **PASS** | API + sidebar button work |
| US-2.2 Multiple messages | **PASS** | Messages saved and ordered |
| US-2.3 Switch conversations | **PASS** | Sidebar click loads messages |
| US-2.4 Delete conversation | **PASS** | API + trash icon in sidebar |
| US-2.5 Streaming AI response | **BLOCKED** | SSE endpoint works, returns 503 without sidecar. No streaming demo possible without a running model provider. |
| US-2.6 Markdown rendering | **BLOCKED** | react-markdown is installed but only renders on AI responses, which require sidecar |

**Phase mapping:** Phase 1 (complete). Streaming demo → requires sidecar deployment or mock provider.

## US-3: Workspaces & Collaboration

| Story | Status | Gap |
|-------|--------|-----|
| US-3.1 Personal workspace | **PASS** | Auto-created on login |
| US-3.2 Create workspace | **PASS** | API + UI (workspace switcher + "New" button) |
| US-3.3 Add member | **API ONLY** | Backend endpoint works. **No UI for member management** — can't add/remove members from the frontend. No member list view. |
| US-3.4 Move conv to workspace | **API ONLY** | `PUT /conversations/:id/workspace` works. **No UI** — no button or menu to move a conversation. |
| US-3.5 Bob sees shared conv | **API ONLY** | ReBAC works. **UI doesn't switch workspace context for conversations** — sidebar shows all user's conversations, not workspace-scoped. |
| US-3.6 Remove member | **API ONLY** | Would need a DELETE member endpoint (not yet built) + UI. |
| US-3.7 Delete workspace | **PASS** | API works |

**Phase mapping:** Phase 3 (partially complete). Major gaps: workspace-scoped conversation views, member management UI, move-to-workspace UI.

## US-4: Document Management (RAG)

| Story | Status | Gap |
|-------|--------|-----|
| US-4.1 Upload document | **API ONLY** | Upload endpoint works. **UI has workspace selector but actual upload is untested end-to-end** because sidecar must be running for ingest. |
| US-4.2 RAG-augmented chat | **BLOCKED** | RAG retrieval is wired into message handler but requires sidecar for embeddings. |
| US-4.3 Multiple formats | **BLOCKED** | docling parser code exists but untested without sidecar. |
| US-4.4 Delete document | **PASS** | API works, UI has delete button |
| US-4.5 Private documents | **API ONLY** | ReBAC on documents not fully wired (documents are filtered by workspace_id, not SpiceDB). |

**Phase mapping:** Phase 3. Major gap: sidecar must be deployed and running for any RAG functionality.

## US-5: Prompt Templates

| Story | Status | Gap |
|-------|--------|-----|
| US-5.1 Create prompt | **PASS** | API works. **No create UI** — prompts page shows list + delete only, no create form. |
| US-5.2 Use prompt in conversation | **API ONLY** | Prompt picker exists in chat empty state but **only works for new conversations, not existing ones**. No way to change system prompt after creation. |
| US-5.3 Share via workspace | **NOT IMPL** | Prompts have workspace_id field but **no workspace selector in prompts UI**. |
| US-5.4 Versioning | **NOT IMPL** | Schema supports versioning (version column) but **no update endpoint creates new versions** — delete + create is the only path. |

**Phase mapping:** Phase 3 (partially complete). Needs: create form, update with versioning, workspace scoping in UI.

## US-6: Administration

| Story | Status | Gap |
|-------|--------|-----|
| US-6.1 View users | **PASS** | API + admin UI |
| US-6.2 Manage providers | **API ONLY** | List + delete work. **No create/edit form in the UI** — admin can only view and delete. |
| US-6.3 Audit log | **PASS** | API works, admin UI shows events. **No filtering UI** — audit tab shows raw list, no filter controls for actor/action/date. |
| US-6.4 System config | **API ONLY** | GET/PUT work. **No UI** — no admin tab for system config. |
| US-6.5 Suspend user | **PASS** | API + UI button |
| US-6.6 Delete user | **PASS** | API + UI button with confirm |
| US-6.7 Audit deleted conv | **PASS** | conversation.delete events appear in audit log |
| US-6.8 Manage MCP | **API ONLY** | CRUD works. **No MCP admin UI** — listed in admin page plan but not implemented. |

**Phase mapping:** Phase 2 (mostly complete). Needs: provider create/edit form, audit filtering, system config tab, MCP admin tab.

## US-7: PAT

| Story | Status | Gap |
|-------|--------|-----|
| US-7.1 Create PAT | **PASS** | API + tokens page with create modal + copy-once alert |
| US-7.2 Use PAT | **PASS** | Scope validation works (chat:read grants read, denies write) |
| US-7.3 Revoke PAT | **PASS** | API + revoke button in UI |
| US-7.4 PAT expiry | **API ONLY** | Expiry field exists but **tokens page doesn't show expiry status** and **no expiry option in create form** (always unlimited). |

**Phase mapping:** Phase 2 (mostly complete). Minor gap: expiry UI.

## US-8: Access Control (ReBAC)

| Story | Status | Gap |
|-------|--------|-----|
| US-8.1 Private by default | **PASS** | Bob gets 404 on Alice's conv |
| US-8.2 Admin grants access | **API ONLY** | WriteRelationships works. **No UI for granting cross-user access.** |
| US-8.3 Team-based access | **API ONLY** | SpiceDB team relationships created on login. **No UI for team-based sharing.** |
| US-8.4 Immediate revocation | **PASS** | FullyConsistent SpiceDB checks |

**Phase mapping:** Phase 2 (backend complete). Major gap: no UI for permission management.

## US-9: Navigation & UX

| Story | Status | Gap |
|-------|--------|-----|
| US-9.1 Page navigation | **PASS** | Chat, Documents, Prompts, Tokens, Admin all navigate |
| US-9.2 Empty states | **PASS** | All pages show appropriate empty states |
| US-9.3 Sidebar toggle | **REMOVED** | Hamburger removed, sidebar always visible |
| US-9.4 Model picker | **PARTIAL** | Shows "default" without sidecar. Would show real models with sidecar running. |

## US-10: Error Handling

| Story | Status | Gap |
|-------|--------|-----|
| US-10.1 Network error | **PARTIAL** | SSE returns 503. **No user-friendly error toast/banner** — errors appear as console errors or JSON. |
| US-10.2 Invalid upload | **NOT IMPL** | No client-side file type validation. |
| US-10.3 Unauthorized admin | **PASS** | 403 returned. **But UI doesn't show error message** — page just fails silently. |
| US-10.4 Expired session | **API ONLY** | 401 returned but **no graceful redirect** — user sees broken page. |

**Phase mapping:** Phase 4 (polish). All error handling UX needs work.

## US-11: CLI

| Story | Status | Gap |
|-------|--------|-----|
| US-11.1 CLI login | **PASS** | Binary builds, OIDC PKCE flow |
| US-11.2 CLI chat | **BLOCKED** | Requires sidecar for streaming response |
| US-11.3 CLI conversation list | **PASS** | Works |
| US-11.4 CLI admin | **PASS** | admin users/providers/mcp list commands work |

---

## Summary: Gaps by Priority

### Critical (blocks user workflows)
1. **No workspace-scoped conversation view** — sidebar shows all conversations regardless of workspace
2. **No member management UI** — can't add/remove workspace members from frontend
3. **No move-to-workspace UI** — can't share conversations from the frontend
4. **No provider create/edit form** — admin can't configure model providers from UI
5. **No prompt create form** — prompts page is list-only, no create button

### Important (reduces usability)
6. **No audit log filtering** — admin sees raw event list, can't filter
7. **No error toasts/banners** — errors are silent or JSON
8. **Session expiry not handled gracefully** — user sees broken page
9. **No PAT expiry option** in create form
10. **No MCP admin UI tab**

### Nice-to-have (polish)
11. Prompt versioning (update creates new version)
12. System config admin tab
13. Permission management UI (grant/revoke access)
14. Client-side file type validation
15. Team-based sharing UI

### Blocked (requires sidecar/infra)
16. Streaming AI responses
17. RAG document ingestion + retrieval
18. Markdown rendering demo
19. CLI chat streaming
