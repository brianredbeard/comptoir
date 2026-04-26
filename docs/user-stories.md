# Chat Platform — User Stories

Complete set of user stories for functional testing. Each story is testable via playwright-cli or API calls.

**Personas:**
- **Alice** — engineer, member of `engineering` team
- **Bob** — data scientist, member of `data-science` team
- **Admin** — platform administrator, member of `platform-admins` team

---

## 1. Authentication & Session Management

### US-1.1: Alice logs in for the first time
- Alice navigates to the platform
- She sees the login page with "Sign in with Keycloak" button
- She clicks the button and is redirected to Keycloak
- She enters her credentials (alice / alice)
- She is redirected back to the platform
- She sees the chat interface with her name "Alice Engineer" in the masthead
- A personal workspace "Alice Engineer's Workspace" is automatically created

### US-1.2: Alice's session persists across page refreshes
- Alice is logged in
- She refreshes the page (F5)
- She remains logged in (not redirected to login)
- Her conversations and workspace are still visible

### US-1.3: Alice logs out
- Alice clicks "Sign out" in the masthead
- She is returned to the login page
- Navigating to any protected page redirects to login
- Her session cookie is cleared

### US-1.4: Alice's session expires
- Alice's session has expired (15 min timeout)
- She tries to access a page
- She is redirected to the login page
- After re-authenticating, she returns to where she was

### US-1.5: Bob cannot access Alice's session
- Alice is logged in in one browser
- Bob opens the platform in a different browser
- Bob sees the login page, not Alice's session
- Bob logs in and sees his own workspace, not Alice's

---

## 2. Chat — Core Workflow

### US-2.1: Alice starts a new conversation
- Alice clicks "New Chat" in the sidebar
- A new conversation appears in the sidebar list
- The chat input is focused and ready
- The model picker shows available models (or "default")
- She types a message and presses Enter
- Her message appears with a "You" label

### US-2.2: Alice sends multiple messages in a conversation
- Alice sends "Hello"
- Her message appears immediately
- She sends "How does authentication work?"
- Both messages are visible in order
- The conversation title in the sidebar reflects the chat

### US-2.3: Alice switches between conversations
- Alice has multiple conversations in the sidebar
- She clicks a different conversation
- The messages for that conversation load
- The previously selected conversation is no longer highlighted
- She switches back — her messages are preserved

### US-2.4: Alice deletes a conversation
- Alice right-clicks or finds a delete action on a conversation
- She confirms the deletion
- The conversation disappears from the sidebar
- The messages are no longer accessible
- If she was viewing that conversation, the main panel shows the empty state

### US-2.5: Alice sees streaming AI response
- Alice sends a message in a conversation connected to a model provider
- She sees a loading indicator
- The AI response appears token by token (streaming)
- When complete, the full response is displayed with an "AI" label
- The loading indicator disappears

### US-2.6: Alice uses markdown in a conversation
- Alice receives a response that contains markdown (code blocks, lists, bold)
- The markdown renders correctly (not as raw text)
- Code blocks have syntax highlighting or at least monospace formatting

---

## 3. Workspaces & Collaboration

### US-3.1: Alice sees her personal workspace
- After login, Alice has a personal workspace
- The workspace appears in a workspace switcher (if implemented) or is the default context
- Conversations she creates belong to this workspace

### US-3.2: Alice creates a shared workspace
- Alice navigates to workspace management
- She creates a new workspace called "Engineering Docs"
- The workspace appears in her workspace list
- She is the owner of the workspace

### US-3.3: Alice adds Bob to a workspace
- Alice opens workspace settings for "Engineering Docs"
- She adds Bob as a "viewer" member
- Bob can now see the workspace in his workspace list
- Bob can view conversations in the workspace
- Bob cannot delete the workspace (he's only a viewer)

### US-3.4: Alice shares a conversation with a workspace
- Alice has a conversation in her personal workspace
- She moves it to the "Engineering Docs" workspace
- Bob (a member of "Engineering Docs") can now see and access the conversation
- The conversation shows in the workspace's conversation list

### US-3.5: Bob accesses a shared conversation
- Bob logs in
- He navigates to the "Engineering Docs" workspace
- He sees Alice's shared conversation
- He can read the messages
- If he has editor role, he can send messages in the conversation

### US-3.6: Alice removes Bob from a workspace
- Alice removes Bob's membership from "Engineering Docs"
- Bob can no longer see the workspace
- Bob can no longer access conversations in that workspace
- Alice's conversations remain unaffected

### US-3.7: Alice deletes a shared workspace
- Alice deletes the "Engineering Docs" workspace
- All members lose access
- Conversations in the workspace are no longer accessible
- The workspace disappears from everyone's list

---

## 4. Document Management (RAG)

### US-4.1: Alice uploads a document
- Alice navigates to the Documents page
- She selects a workspace context
- She chooses a PDF file and clicks Upload
- The document appears in the list with status "pending" then "processing"
- Eventually the status changes to "ready" with a chunk count

### US-4.2: Alice asks a question about a document
- Alice has uploaded a document to a workspace
- She starts a chat in that workspace
- She asks a question related to the document content
- The AI response includes information from the document
- The response references the source document

### US-4.3: Alice uploads multiple document types
- Alice uploads a PDF → status becomes "ready"
- Alice uploads a DOCX → status becomes "ready"
- Alice uploads an HTML file → status becomes "ready"
- Alice uploads a plain text file → status becomes "ready"
- All documents are searchable via RAG

### US-4.4: Alice deletes a document
- Alice deletes a document from the list
- The document and its chunks are removed
- Future chat queries no longer reference that document
- The document disappears from the list

### US-4.5: Bob cannot see Alice's private documents
- Alice uploads a document to her personal workspace
- Bob cannot see it in the documents list
- Bob's chat does not retrieve chunks from Alice's documents

---

## 5. Prompt Templates

### US-5.1: Alice creates a prompt template
- Alice navigates to the Prompts page
- She creates a new template: "Code Reviewer" with content "You are an expert code reviewer..."
- The template appears in the list with version 1
- She can tag it with "engineering", "code-review"

### US-5.2: Alice uses a prompt template in a conversation
- Alice starts a new conversation
- She selects the "Code Reviewer" prompt as the system prompt
- When she sends a message, the AI behaves according to the prompt template

### US-5.3: Alice shares a prompt template via workspace
- Alice creates a prompt in the "Engineering Docs" workspace
- Bob (a workspace member) can see and use the prompt
- Bob cannot edit it (he's a viewer)

### US-5.4: Alice updates a prompt template (versioning)
- Alice edits an existing prompt template
- A new version is created (version 2)
- The old version is preserved
- Conversations using the old version continue with their original system prompt

---

## 6. Administration

### US-6.1: Admin views all users
- Admin logs in and navigates to Admin > Users tab
- He sees all registered users: alice, bob, admin, etc.
- Each user shows email, display name, status (active/suspended), last login
- Non-admin users (alice, bob) cannot access this page (403)

### US-6.2: Admin manages model providers
- Admin navigates to Admin > Providers tab
- He sees configured model providers
- He can create a new provider (name, type, endpoint URL)
- He can enable/disable a provider
- He can delete a provider
- Changes affect which models are available to users

### US-6.3: Admin views the audit log
- Admin navigates to Admin > Audit Log tab
- He sees recent platform activity (logins, conversation creates, deletes, uploads)
- Each entry shows: timestamp, actor, action, resource type, resource ID
- He can filter by action type, actor, or time range
- Non-admin users cannot access the audit log

### US-6.4: Admin manages system configuration
- Admin navigates to Admin > System (if implemented in UI)
- He can set configuration values (JSON key-value)
- Changes take effect for the platform

### US-6.5: Admin suspends a user
- Admin changes a user's status from "active" to "suspended"
- The suspended user's existing sessions are invalidated
- The suspended user cannot log in
- The suspended user's content remains accessible to workspace members

### US-6.6: Admin deletes a user
- Admin deletes a user account
- The user can no longer log in
- The user's personal workspace is archived or transferred
- Conversations owned by the user in shared workspaces remain accessible
- The deletion is recorded in the audit log

### US-6.7: Admin views audit trail for a deleted conversation
- Alice deletes a conversation
- Admin searches the audit log for "conversation.delete" events
- He can see who deleted what, and when
- The audit entry includes the conversation ID for forensics

### US-6.8: Admin manages MCP servers
- Admin creates an MCP server definition (name, endpoint, transport)
- Admin grants invoke permission to specific users or teams
- Users with permission can invoke the MCP server
- Users without permission get 403

---

## 7. Personal Access Tokens (PAT)

### US-7.1: Alice creates a PAT
- Alice navigates to token management (or uses the API)
- She creates a PAT with name "CI Bot" and scopes ["chat:read"]
- The plaintext token (cpat_...) is shown ONCE
- She copies it — it will never be shown again
- The token appears in her token list (metadata only, no value)

### US-7.2: Alice uses a PAT to access the API
- Alice uses her PAT as a Bearer token in an API request
- `GET /api/v1/conversations` returns her conversations (chat:read scope)
- `POST /api/v1/conversations` is rejected with 403 (missing chat:write scope)

### US-7.3: Alice revokes a PAT
- Alice deletes a PAT from her token list
- The token immediately stops working
- API requests with the revoked token get 401

### US-7.4: PAT expires
- Alice created a PAT with a 7-day expiry
- After 7 days, the token is rejected with 401
- The token still appears in her list but is marked as expired

---

## 8. Access Control (ReBAC)

### US-8.1: Conversations are private by default
- Alice creates a conversation
- Bob cannot see it in his conversation list
- Bob cannot access it by ID (gets 404)
- Only Alice can see, edit, and delete her conversations

### US-8.2: Admin grants cross-user access
- Admin grants Bob "viewer" access to Alice's conversation
- Bob can now see and read the conversation
- Bob cannot delete it (viewer, not owner/manager)
- Admin revokes access — Bob gets 404 again

### US-8.3: Team-based access
- Alice is in the "engineering" team (from Keycloak)
- Admin grants the "engineering" team viewer access to a resource
- All engineering team members can access it
- Bob (data-science team) cannot access it
- A new engineering team member gets access automatically on login

### US-8.4: Access revocation is immediate
- Bob has access to a conversation
- Admin revokes Bob's access
- Bob's very next request to that conversation returns 404
- There is no cache delay — SpiceDB checks are fully consistent

---

## 9. Navigation & UX

### US-9.1: Navigation between pages
- Alice can navigate between Chat, Documents, Prompts, and Admin using the masthead nav
- The active page is highlighted in the nav
- Each page loads correctly without errors
- The browser URL updates to match the page (/documents, /prompts, /admin)

### US-9.2: Empty states
- New user sees "No conversations yet" with a "New Chat" button
- Documents page with no documents shows "No documents uploaded"
- Prompts page with no prompts shows "No prompt templates"
- Admin providers page shows "No providers configured"

### US-9.3: Sidebar toggle
- Alice clicks the hamburger menu to collapse the sidebar
- The main content area expands
- She clicks again to expand the sidebar

### US-9.4: Model picker
- The model picker dropdown shows available models
- If no providers are configured, it shows "default" or "No models available"
- Selecting a model applies to new conversations

---

## 10. Error Handling

### US-10.1: Network error during chat
- Alice sends a message but the sidecar is down
- She sees a meaningful error message (not a blank screen)
- She can retry or continue using other features

### US-10.2: Invalid file upload
- Alice tries to upload an unsupported file type
- She gets a clear error message
- The file is not processed

### US-10.3: Unauthorized access attempt
- Alice tries to access /admin (she's not an admin)
- She gets a 403 error or is redirected
- She does not see admin data

### US-10.4: Expired session during operation
- Alice's session expires while she's typing a message
- When she clicks Send, she's redirected to login
- After re-authenticating, she can continue (ideally without losing the draft)

---

## 11. CLI

### US-11.1: CLI login
- Alice runs `chatui login`
- Browser opens to Keycloak
- She authenticates
- Terminal shows "Logged in successfully!"
- Token is stored securely

### US-11.2: CLI chat
- Alice runs `chatui chat "What is Go?"`
- A streaming response appears in the terminal
- The conversation is saved and visible in the web UI

### US-11.3: CLI conversation list
- Alice runs `chatui conversations list`
- She sees a table of her conversations with ID, title, model, last updated

### US-11.4: CLI admin commands
- Admin runs `chatui admin users list` — sees all users
- Admin runs `chatui admin providers list` — sees providers
- Alice runs `chatui admin users list` — gets "Admin access required" error

---

## 12. OpenAPI & Integration

### US-12.1: OpenAPI spec is accessible
- `GET /api/v1/openapi.json` returns a valid OpenAPI 3.1 spec
- The spec lists all API endpoints
- External tools can import the spec for API exploration

### US-12.2: Alice sends a stateless completion via PAT
- Alice has a PAT with `chat:write` scope
- She sends `POST /api/v1/openai/v1/chat/completions` with `Authorization: Bearer cpat_...`
- Request body: `{"model": "anthropic/claude-sonnet-4-20250514", "messages": [{"role": "user", "content": "Hello"}]}`
- She receives a standard OpenAI ChatCompletion JSON response with the model's reply
- No conversation is created in the database

### US-12.3: Alice streams a completion via PAT
- Alice sends the same request with `"stream": true`
- She receives SSE chunks in OpenAI format (`data: {"id":"...","choices":[...]}\n\n`)
- The stream ends with `data: [DONE]\n\n`
- Each chunk contains a `delta.content` field with incremental text

### US-12.4: Alice lists available models via the OpenAI models endpoint
- Alice sends `GET /api/v1/openai/v1/models` with her PAT
- She receives an OpenAI-format models list: `{"object": "list", "data": [{"id": "anthropic/claude-sonnet-4-20250514", "object": "model", ...}]}`
- Only enabled models from configured providers are returned

### US-12.5: Goose connects to chatplatform as a custom provider
- Alice configures Goose with a custom provider JSON pointing at `https://server/api/v1/openai`
- She sets `CHATPLATFORM_API_KEY=cpat_...` in her environment
- Goose sends completions through chatplatform and receives responses
- Alice can use Goose for coding tasks backed by chatplatform's managed LLM providers

### US-12.6: Unauthenticated request is rejected
- A client sends `POST /api/v1/openai/v1/chat/completions` without an Authorization header
- The server returns 401 Unauthorized
- A client sends the request with an expired or invalid PAT
- The server returns 401 Unauthorized

### US-12.7: PAT without chat:write scope is rejected
- Alice has a PAT with only `chat:read` scope
- She sends `POST /api/v1/openai/v1/chat/completions`
- The server returns 403 Forbidden (missing `chat:write` scope)
- `GET /api/v1/openai/v1/models` with `chat:read` succeeds (read-only)

### US-12.8: Alice's budget and pricing policies still apply to stateless completions
- Alice has a PAT with `chat:write` scope
- Her organization has configured model pricing and a monthly budget
- She sends `POST /api/v1/openai/v1/chat/completions`
- If the requested model has no pricing configured, the server rejects the request
- If Alice has exceeded her monthly budget, the server rejects the request
- If the request succeeds, token usage is recorded for reporting and chargeback
- The stateless endpoint does not bypass the same governance controls used by the conversation API

### US-12.10: Unauthenticated and insufficient-scope clients are rejected end-to-end
- A client sends `POST /api/v1/openai/v1/chat/completions` without a session or bearer token
- The real server middleware returns 401 Unauthorized
- A client sends the same request with an invalid or expired bearer token
- The server returns 401 Unauthorized
- A client sends the request with a PAT lacking `chat:write`
- The server returns 403 Forbidden
- These behaviors are verified through tests that include the real auth middleware path, not just handler-only unit tests

### US-12.11: OpenAI-compatible endpoints appear in the published API spec
- Carol opens `/api/v1/openapi.json`
- She sees `/openai/v1/chat/completions` documented in the API spec
- She sees `/openai/v1/models` documented in the API spec
- The documented request and response shapes match the implemented endpoint behavior closely enough for client integration
- External integrators can discover the new API surface without reading source code

---

## 13. Agent Blueprints & Installs

### US-13.1: Alice creates an agent blueprint in her workspace
- Alice is logged in and in her workspace
- She creates a blueprint with name "Sales Bot", slug "sales-bot", description "Handles inbound leads"
- The blueprint is created with status `draft` and visibility `private`
- It has no published versions yet (`current_version_id` is null)

### US-13.2: Alice publishes a blueprint version
- Alice has a draft blueprint "Sales Bot" in her workspace
- She creates version "1.0.0" with a manifest containing instructions and tool requirements
- The version is created as an immutable record
- The blueprint status transitions from `draft` to `published`
- The blueprint's `current_version_id` points to the new version

### US-13.3: Alice updates blueprint visibility for cross-workspace install
- Alice has a published blueprint with visibility `private`
- She updates visibility to `org`
- Other workspaces can now discover and install the blueprint

### US-13.4: Bob cannot install a private blueprint from Alice's workspace
- Alice has a published blueprint with visibility `private`
- Bob tries to install it from his workspace
- The install is rejected — private blueprints cannot be installed cross-workspace
- Bob receives a 400 error explaining the restriction

### US-13.5: Bob installs a published visible blueprint
- Alice has a published blueprint with visibility `org`
- Bob installs it into his workspace with display name "My Sales Bot"
- The install is created with status `active` and update channel `pinned`
- Bob's install references Alice's blueprint and version but runs in Bob's workspace
- Bob's workspace is billed for execution, not Alice's

### US-13.6: Bob repins an install to a different version
- Alice publishes version "1.1.0" of her blueprint
- Bob's install is pinned to "1.0.0"
- Bob repins his install to version "1.1.0"
- The install's `blueprint_version_id` is updated
- The repin validates that the new version belongs to the same blueprint

### US-13.7: Alice deletes a blueprint — installs are orphaned
- Alice deletes her "Sales Bot" blueprint
- All versions are cascade-deleted
- Bob's install has `blueprint_id` and `blueprint_version_id` set to NULL (orphaned)
- Bob's install still appears in his workspace data for audit purposes
- Orphaned installs are excluded from list queries

### US-13.8: Update/delete on nonexistent resource returns error
- Bob tries to update a blueprint that doesn't exist or belongs to another workspace
- The API returns an error (not a silent success)
- Same behavior for delete operations on nonexistent resources

### US-13.9: Invalid enum values are rejected
- Alice tries to set blueprint status to "banana"
- The API returns 400 with an error explaining valid values (draft, published, archived)
- Same validation applies to visibility (private, org, public_internal) and install update_channel (pinned, auto_minor, auto_patch)

### US-13.10: All agent mutations are audit-logged
- Every create, update, delete, publish, and repin operation on blueprints and installs creates an audit log entry
- Audit entries include the actor, resource type, resource ID, and event type

---

## 14. Workspace Execution Engine

### US-14.1: Alice triggers a real installed automation and sees a completed run
- Alice has a published blueprint installed in her workspace
- She creates a manual run for that install
- The execution engine claims and executes the run against a real configured LLM provider
- The run transitions from `pending` to `running` to `completed`

### US-14.2: Alice sees durable output artifacts for a completed run
- A real run completes successfully
- The final `agent_runs.artifacts` payload contains model metadata and generated content
- The artifact schema is stable enough for automated assertions

### US-14.3: Bob's workspace billing and isolation remain local during execution
- Alice publishes a blueprint
- Bob installs it in his own workspace
- Bob triggers a run
- The run is stored under Bob's workspace and billed to Bob's workspace, not Alice's

### US-14.4: An orphaned install version still fails clearly at execution time
- A run exists for an install whose pinned version or install linkage has become invalid
- The engine fails the run gracefully
- The failure is visible in the final run state and error message

### US-14.5: Run execution is auditable after completion
- Alice triggers a manual run
- Audit evidence exists for the run mutation path and execution-side tool/provider activity that the system is designed to emit
- An operator can reconstruct what happened from persisted records

### US-15.1: Alice runs an automation that must call a workspace MCP tool before finishing
- Alice installs an automation whose instructions require a tool result
- The run invokes a real MCP tool assigned to her workspace
- The run completes successfully after one or more tool turns

### US-15.2: Alice can inspect ordered tool-call and tool-result events after execution
- A multi-turn tool-assisted run completes
- The run's event history shows `tool_call` and `tool_result` events in the order they occurred
- Each event contains enough structured data for debugging

### US-15.3: Bob sees permission denial instead of unauthorized tool execution
- Bob runs an automation in a workspace without tool permission for a target MCP server
- The tool loop receives a permission denial result
- The run remains safe and observable

### US-15.4: A tool-assisted run can perform more than one tool turn
- The automation requires at least two LLM/tool iterations
- The persisted event history shows multiple tool cycles
- The final completion reflects the later tool outputs, not just the first turn

### US-15.5: Tool-call audit evidence identifies the workspace principal
- An automated run uses MCP tools
- Persisted audit events attribute the tool invocation to the initiating user principal
- Operators can connect run history and MCP audit history

---

## 16. Workspace Execution Reliability

### US-16.1: Alice triggers several runs and the engine respects worker-pool bounds
- Multiple runnable installs are triggered at once
- The engine claims only as many runs as it can dispatch safely
- No claimed run is stranded without execution ownership
- All runs eventually reach terminal states (completed, failed, or cancelled)

### US-16.2: Alice cancels a long-running run and sees it stop cleanly
- A run enters active execution
- Alice cancels it while it is in flight
- The final run state is `cancelled`
- No later failure/completion transition corrupts the state

### US-16.3: Bob sees a slow run fail with timeout rather than hanging forever
- A run exceeds the execution timeout budget (5 minutes default)
- The engine transitions it to `failed`
- The stored error message explains the timeout

### US-16.4: An interrupted server recovers orphaned running runs on restart
- The process stops after marking runs `running`
- On restart, the engine fails stale orphaned runs (older than 10 minutes)
- Operators are not left with indefinite `running` rows

### US-16.5: Alice can reason about run outcomes under contention
- Under concurrent execution load, completed, failed, and cancelled runs all end in durable, mutually consistent states
- No duplicate completion or invalid terminal transitions occur

---

## Missing Features Identified

Based on these user stories, the following features are **not yet implemented** but are referenced:

1. **US-2.4**: No delete UI on conversations (sidebar has no delete action)
2. **US-3.1**: No workspace switcher in the UI
3. **US-3.3**: No workspace member management UI
4. **US-4.1**: Documents page doesn't have workspace context selector
5. **US-5.2**: No UI to apply prompt template as system prompt when creating conversation
6. **US-6.5/6.6**: No user suspend/delete functionality
7. **US-6.4**: No system config UI (API exists, no admin tab for it)
8. **US-7.1**: No PAT management UI (API exists, no page for it)
9. **US-9.4**: Model picker shows "default" — no real model discovery without running sidecar
10. **US-2.5/2.6**: Chat streaming and markdown only work when AI sidecar is connected

These gaps should be prioritized before considering Phase 4.
