# Chat Sidebar Overhaul Implementation Plan

Created: 2026-04-17
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Replace the flat conversation list with a grouped sidebar organized by workspace, with collapsible sections, conversation context menus (rename, move, fork, delete), workspace header menus, and member management.

**Architecture:** Frontend-heavy change — new `GroupedConversationList` component with PatternFly `ExpandableSection` per workspace. Three new backend endpoints: conversation rename, conversation fork, user search by email. Workspace member management via existing SpiceDB integration + new list/remove member endpoints.

**Tech Stack:** React + PatternFly 6 (ExpandableSection, Dropdown, Modal, TextInput), Go API endpoints, SpiceDB for workspace permissions.

## Scope

### In Scope

- Sidebar: conversations grouped by workspace in collapsible sections
- Personal section (workspace_id=NULL) always first, expanded by default
- Conversation context menu: rename (inline edit), move to workspace, fork from here, delete
- Workspace header menu: new conversation in workspace, manage members, workspace settings, delete workspace
- Member management modal: add by email search (local users table), role selection, remove
- Backend: PATCH /conversations/{id}/title, POST /conversations/{id}/fork, GET /users/search, GET/DELETE /workspaces/{id}/members
- Frontend `Conversation` type updated to include workspace_id

### Out of Scope

- Workspace creation wizard (use existing POST /workspaces)
- Workspace settings modal (name/description editing — deferred)
- Drag-and-drop conversation reordering
- Conversation search/filter within sidebar
- Message-level "Fork from here" UI (backend supports `from_message_id`, message context menu deferred to Message Management plan)

## Approach

**Chosen:** Frontend grouping with expandable sections

**Why:** Conversations already have `workspace_id` in the DB. The API returns them flat — the frontend groups by workspace_id client-side. This avoids a new "grouped" API endpoint and keeps the backend simple. PatternFly ExpandableSection provides collapse/expand with accessibility built in.

**Alternatives considered:**
- *Server-side grouping* — new API returns conversations nested under workspace objects. Rejected: adds backend complexity for a presentation concern, and the flat list is already permission-filtered via SpiceDB.
- *PatternFly TreeView* — hierarchical navigation component. Rejected: too heavy for 5-10 workspace groups, designed for file browser patterns.

## Context for Implementer

- **Current sidebar:** `web/src/components/ConversationList.tsx` — flat list with delete button only, no context menu
- **Conversation model:** `pkg/models/conversation.go` — has `WorkspaceID *uuid.UUID`, already stored in DB
- **Frontend Conversation type:** `web/src/api/client.ts:38-45` — missing workspace_id field, needs update
- **Workspace API:** `web/src/api/workspaces.ts` — list/create only, needs member endpoints
- **Workspace backend:** `internal/collab/handler.go` — CRUD + AddMember, uses SpiceDB for permissions
- **Move to workspace:** `internal/chat/handler.go:HandleMoveToWorkspace` + `internal/chat/routes.go:18` — already exists as PUT /conversations/{id}/workspace
- **Chat page:** `web/src/pages/ChatPage.tsx` — manages state, passes conversations to ConversationList
- **Workspace list:** Uses SpiceDB `LookupResources` with `view` permission — user only sees workspaces they have access to
- **PatternFly patterns:** Use `ExpandableSection` for collapsible groups, `Dropdown` with `DropdownItem` for context menus, `Modal` for member management

## Runtime Environment

- Go API: port 8080, `./chatplatform-server`
- PostgreSQL: berstuk.lan:5432
- SpiceDB: berstuk.lan:50051
- Test model: gemini-2.5-flash-lite (cheapest)

## Assumptions

- Conversations API already returns workspace_id (it's in the Go model but frontend type doesn't include it) — Tasks 1, 5 depend on this
- SpiceDB workspace relations support `owner`, `admin`, `editor`, `viewer` roles — confirmed in `deploy/dev/spicedb/schema.zed:10-13` — Tasks 2, 6 depend on this
- Users table is populated by OIDC login sync — Task 3 depends on this
- Fork creates a new conversation with copied messages, gets its own SpiceDB owner tuple — Task 3 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Large number of workspaces causes sidebar scroll | Low | Low | Collapsed by default except Personal; add scroll to sidebar overflow |
| Fork with many messages is slow | Low | Medium | Copy messages in a single INSERT...SELECT, not row-by-row |
| User search returns too many results | Low | Low | Limit to 10 results, require 3+ characters |

## Goal Verification

### Truths

1. Conversations appear grouped by workspace with Personal section first
2. Clicking a workspace section header expands/collapses its conversations
3. Right-clicking or clicking ⋮ on a conversation shows rename, move, fork, delete options
4. Rename edits the title inline and saves on Enter/blur
5. Move to workspace relocates the conversation to a different section
6. Fork creates a new conversation with messages up to the selected point
7. Workspace header ⋮ shows new conversation, manage members, delete options
8. Member management modal allows adding users by email and removing existing members

### Artifacts

1. `web/src/components/GroupedConversationList.tsx` — grouped sidebar
2. `web/src/components/ConversationContextMenu.tsx` — context menu
3. `web/src/components/WorkspaceMemberModal.tsx` — member management
4. `internal/chat/handler.go` — fork + rename endpoints
5. `internal/collab/handler.go` — list/remove member endpoints

## E2E Test Scenarios

### TS-001: Grouped Sidebar Navigation
**Priority:** Critical
**Preconditions:** Logged in as admin, at least one workspace exists with conversations
**Mapped Tasks:** Task 1, Task 5

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to Chat page | Sidebar shows "Personal" section expanded with personal conversations |
| 2 | Observe workspace sections | Other workspaces appear as collapsed sections below Personal |
| 3 | Click workspace section header | Section expands showing its conversations |
| 4 | Click same header again | Section collapses |

### TS-002: Conversation Context Menu
**Priority:** Critical
**Preconditions:** Logged in, at least one conversation exists
**Mapped Tasks:** Task 2, Task 5, Task 6

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Click ⋮ on a conversation | Context menu shows: Rename, Move to..., Fork, Delete |
| 2 | Click "Rename" | Title becomes editable inline |
| 3 | Type new name, press Enter | Title updates, context menu closes |
| 4 | Click ⋮ again, click "Delete" | Confirmation dialog appears, conversation removed on confirm |

### TS-003: Fork Conversation
**Priority:** High
**Preconditions:** Conversation with at least 3 messages
**Mapped Tasks:** Task 3, Task 6

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Click ⋮ on conversation, click "Fork" | New conversation appears in sidebar |
| 2 | Click the forked conversation | Messages from original conversation are present |

### TS-004: Workspace Member Management
**Priority:** High
**Preconditions:** Logged in as workspace owner
**Mapped Tasks:** Task 4, Task 7

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Click ⋮ on workspace header | Menu shows: New conversation, Manage members, Delete |
| 2 | Click "Manage members" | Modal opens with current member list |
| 3 | Type email in search box | Matching users appear as suggestions |
| 4 | Select user and role, click Add | User appears in member list |

## Progress Tracking

- [x] Task 1: Backend — conversation rename + fork endpoints
- [x] Task 2: Backend — user search + workspace member list/remove
- [x] Task 3: Frontend — update Conversation type + workspace API
- [x] Task 4: Frontend — GroupedConversationList component
- [x] Task 5: Frontend — conversation context menu (rename, move, fork, delete)
- [x] Task 6: Frontend — workspace header menu + member management modal

**Total Tasks:** 6 | **Completed:** 6 | **Remaining:** 0

## Implementation Tasks

### Task 1: Backend — Conversation Rename + Fork Endpoints

**Objective:** Add PATCH /conversations/{id}/title for inline rename and POST /conversations/{id}/fork for conversation forking.

**Dependencies:** None

**Files:**

- Modify: `internal/chat/handler.go` — add HandleRenameConversation, HandleForkConversation
- Modify: `internal/chat/store.go` — add UpdateTitle, Fork methods
- Modify: `internal/chat/routes.go` — register new routes

**Key Decisions / Notes:**

- Rename: `PATCH /conversations/{id}/title` with `{"title": "new name"}`. ReBAC check: need `edit` permission.
- Fork: `POST /conversations/{id}/fork` with optional `{"from_message_id": "..."}`. Copies all messages up to that point into a new conversation. New conversation gets its own SpiceDB owner tuple. ReBAC check: need `view` permission on source.
- Fork implementation: `INSERT INTO messages (...) SELECT ... FROM messages WHERE conversation_id = $1 AND created_at <= (SELECT created_at FROM messages WHERE id = $2)` — single SQL statement, not row-by-row.
- Both endpoints follow existing patterns in handler.go (UUID parsing, auth check, audit log).

**Definition of Done:**

- [ ] PATCH /conversations/{id}/title updates title
- [ ] POST /conversations/{id}/fork creates new conversation with copied messages (count matches original)
- [ ] Fork with from_message_id copies only messages up to and including that message (count verified)
- [ ] Both endpoints require authentication and ReBAC permissions
- [ ] `go test ./internal/chat/...` passes

---

### Task 2: Backend — User Search + Workspace Member Management

**Objective:** Add user search by email and workspace member list/remove endpoints.

**Dependencies:** None

**Files:**

- Modify: `internal/admin/user_store.go` — add SearchByEmail method
- Create: `internal/collab/member_handler.go` — list members, remove member, search users
- Modify: `internal/collab/handler.go` — register new routes

**Key Decisions / Notes:**

- User search: `GET /users/search?email=<query>` — queries local users table (OIDC-synced), ILIKE match, limit 10, require 3+ chars. Returns `[{id, email, display_name}]`.
- List members: `GET /workspaces/{id}/members` — queries SpiceDB for all relations on workspace resource, enriches with user data from DB.
- Remove member: `DELETE /workspaces/{id}/members/{userId}` — removes SpiceDB relationship.
- Search endpoint is global (any authenticated user can search), but member management requires workspace `admin` or `owner` permission.

**Definition of Done:**

- [ ] GET /users/search?email=alice returns matching users from DB
- [ ] GET /workspaces/{id}/members returns member list with roles
- [ ] DELETE /workspaces/{id}/members/{userId} removes member
- [ ] Member operations check SpiceDB permissions
- [ ] `go test ./...` passes

---

### Task 3: Frontend — Update Types + Workspace API

**Objective:** Update the Conversation interface to include workspace_id and add workspace member API methods.

**Dependencies:** Task 1, Task 2

**Files:**

- Modify: `web/src/api/client.ts` — add workspace_id to Conversation interface, add rename/fork methods
- Modify: `web/src/api/workspaces.ts` — add listMembers, addMember, removeMember, searchUsers methods

**Key Decisions / Notes:**

- `Conversation` interface: add `workspace_id?: string` field
- API methods: `renameConversation(id, title)`, `forkConversation(id, fromMessageId?)`, `searchUsers(email)`, `listMembers(workspaceId)`, `removeMember(workspaceId, userId)`
- Follow existing patterns in client.ts (use `request<T>` helper)

**Definition of Done:**

- [ ] Conversation type includes workspace_id
- [ ] All new API methods callable from frontend
- [ ] `npm run build` succeeds

---

### Task 4: Frontend — GroupedConversationList Component

**Objective:** Replace the flat ConversationList with workspace-grouped expandable sections.

**Dependencies:** Task 3
**Mapped Scenarios:** TS-001

**Files:**

- Create: `web/src/components/GroupedConversationList.tsx`
- Modify: `web/src/pages/ChatPage.tsx` — use GroupedConversationList instead of ConversationList

**Key Decisions / Notes:**

- Group conversations by `workspace_id`: null → "Personal", others → workspace name
- Fetch workspaces list to map IDs to names (use existing `workspacesApi.list()`)
- "Personal" section always first, expanded by default. Others collapsed.
- Use PatternFly `ExpandableSection` for each workspace group
- Each conversation row shows title + ⋮ button for context menu (wired in Task 5)
- Active conversation highlighted with primary background color
- "New Chat" button at top (creates in Personal by default)
- Empty state when no conversations exist

**Definition of Done:**

- [ ] Conversations grouped by workspace
- [ ] Personal section first and expanded
- [ ] Other sections collapsed by default
- [ ] Click section header toggles expand/collapse
- [ ] Active conversation visually highlighted
- [ ] `npm run build` succeeds

---

### Task 5: Frontend — Conversation Context Menu

**Objective:** Add a context menu (⋮ dropdown) to each conversation with rename, move, fork, delete actions.

**Dependencies:** Task 3, Task 4
**Mapped Scenarios:** TS-002, TS-003

**Files:**

- Create: `web/src/components/ConversationContextMenu.tsx`
- Modify: `web/src/components/GroupedConversationList.tsx` — integrate context menu

**Key Decisions / Notes:**

- PatternFly `Dropdown` with `DropdownItem` entries
- **Rename:** Sets conversation title to editable `TextInput` inline. Save on Enter or blur, cancel on Escape. Calls `api.renameConversation(id, newTitle)`.
- **Move to...:** Opens submenu/modal with list of user's workspaces. Calls existing `PUT /conversations/{id}/workspace`.
- **Fork:** Calls `api.forkConversation(id)`. New conversation appears in sidebar, auto-selected.
- **Delete:** Confirmation dialog (PatternFly Modal with danger button). Calls existing `api.deleteConversation(id)`.

**Definition of Done:**

- [ ] ⋮ button visible on each conversation row
- [ ] Menu opens with Rename, Move to, Fork, Delete items
- [ ] Rename edits inline, saves on Enter
- [ ] Move shows workspace list, relocates conversation
- [ ] Fork creates new conversation visible in sidebar
- [ ] Delete shows confirmation, removes on confirm
- [ ] All actions update sidebar state without full reload

---

### Task 6: Frontend — Workspace Header Menu + Member Modal

**Objective:** Add workspace section header actions and member management modal.

**Dependencies:** Task 3, Task 4
**Mapped Scenarios:** TS-004

**Files:**

- Create: `web/src/components/WorkspaceMemberModal.tsx`
- Modify: `web/src/components/GroupedConversationList.tsx` — add ⋮ menu to workspace headers

**Key Decisions / Notes:**

- Workspace header: `[▼ Workspace Name ⋮]` — ⋮ opens dropdown with: "New conversation", "Manage members", "Delete workspace"
- "New conversation": creates conversation with `workspace_id` set, auto-selects it
- "Manage members" opens `WorkspaceMemberModal`:
  - Shows current members with roles (owner, admin, editor, viewer)
  - Email search input (3+ chars triggers `searchUsers`, shows results as dropdown)
  - Role select (viewer/editor/admin) + Add button
  - Remove button per member (not for owner)
  - Owner shown but not removable
- "Delete workspace": confirmation modal, removes workspace and ungroups its conversations (sets workspace_id=NULL)
- Workspace header menu items filtered by role: all members see "New conversation", only admin/owner see "Manage members" and "Delete workspace"
- PatternFly `Modal` for member management, `TextInput` for email search

**Definition of Done:**

- [ ] ⋮ menu on workspace section headers
- [ ] "New conversation" creates in that workspace
- [ ] "Manage members" opens modal with member list
- [ ] Email search finds users from local DB
- [ ] Add member with role works
- [ ] Remove member works (except owner)
- [ ] "Delete workspace" with confirmation
- [ ] Workspace header menu items visible only to authorized roles (viewer sees "New conversation" only)
- [ ] `npm run build` succeeds

## Deferred Ideas

- Drag-and-drop conversation reordering within/between sections
- Conversation search/filter in sidebar
- Workspace settings modal (edit name, description, cost center)
- Workspace creation wizard with templates
