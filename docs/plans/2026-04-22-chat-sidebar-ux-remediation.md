# Chat Sidebar UX Remediation Plan

**Status:** SUPERSEDED
**Superseded by:** `2026-04-17-chat-sidebar-overhaul.md` (VERIFIED), `2026-04-22-power-user-history-management.md` (VERIFIED)
**Unimplemented residuals:** Draft-first conversation creation, auto-titling, visual contrast remediation, semantic color tokens. See `2026-04-25-portfolio-triage-and-local-deprecation.md` Tier 3 item 5 for disposition.

## Summary

The current chat sidebar and empty-chat workflow create a high-friction cleanup problem:

- many conversations are created with the literal title `New Chat`
- duplicate entries are visually indistinguishable
- cleanup is strictly per-item through a small overflow menu
- there is no search, filter, sort, or bulk action model
- the overall visual hierarchy is weak because the sidebar, main canvas, and empty state rely on very light surfaces with low-contrast secondary text

This plan defines a concrete remediation path for the chat sidebar UX and adjacent visual issues in `chatplatform`.

## Review Evidence

The findings in this plan are supported by fresh desktop screenshots captured from the running local application on April 22, 2026:

- Full UI capture: [chatplatform-screen.png](/tmp/chatplatform-screen.png)
- Top navigation crop: [topnav.png](/tmp/topnav.png)
- Sidebar crop: [sidebar.png](/tmp/sidebar.png)
- Main header crop: [main_header.png](/tmp/main_header.png)
- Empty-state crop: [empty_state.png](/tmp/empty_state.png)
- Composer crop: [composer.png](/tmp/composer.png)

Observed from the live capture:

- The screen is dominated by white and very light gray surfaces with limited midtone separation.
- The sidebar, main canvas, and composer region are visually closer in tone than they should be.
- The empty-state region is especially washed out because the panel, background, and supporting text sit in a narrow low-emphasis value range.
- The top navigation has a strong black background, but inactive labels read much dimmer than the selected tab, creating uneven readability.

Observed palette dominance from the live screenshot:

- Full screen is primarily composed of values near `(255, 255, 255)` and `(228, 228, 228)`.
- Sidebar is primarily near-white with weak tonal differentiation between container and row surfaces.
- Empty-state region is primarily composed of `(228, 228, 228)`, `(240, 240, 240)`, and `(255, 255, 255)`.

## Current State

### Observed from UI

- The sidebar contains many duplicate `New Chat` items with no disambiguating metadata.
- The left rail has weak visual grouping between workspace headers, conversation rows, and saved content.
- The main chat canvas uses low-contrast secondary text and weak panel separation.
- The top navigation uses dim inactive labels on a dark background.

### Observed from implementation

- New conversations are explicitly created with the title `New Chat` in [ChatPage.tsx](/Users/bharrington/Projects/redhat/chatui/chatplatform/web/src/pages/ChatPage.tsx).
- Conversations are rendered as title-only rows in [GroupedConversationList.tsx](/Users/bharrington/Projects/redhat/chatui/chatplatform/web/src/components/GroupedConversationList.tsx).
- Row actions are hidden behind a per-item overflow menu in [ConversationContextMenu.tsx](/Users/bharrington/Projects/redhat/chatui/chatplatform/web/src/components/ConversationContextMenu.tsx).
- There is no conversation search, no untitled-chat grouping, and no bulk selection state in [GroupedConversationList.tsx](/Users/bharrington/Projects/redhat/chatui/chatplatform/web/src/components/GroupedConversationList.tsx).
- Saved queries are visually and behaviorally separate from conversations, but they compete for the same sidebar attention in [SavedQueriesList.tsx](/Users/bharrington/Projects/redhat/chatui/chatplatform/web/src/components/SavedQueriesList.tsx).

## UX Problems

### Primary user problems

1. Users cannot distinguish between duplicate untitled chats quickly enough to manage them safely.
2. Users cannot clean up duplicates efficiently because every delete is a separate precision task.
3. Users cannot scan the sidebar effectively because the information density is low but the item count is high.
4. Users do not get enough feedback about which chats are empty, recent, active, or safe to delete.

### Visual design problems

1. Secondary text contrast is too low in the sidebar, empty state, and top navigation.
2. Surface differentiation is weak between sidebar, main panel, input card, and empty-state container.
3. The accent system is inconsistent. Blue is used for some actions and states, but the rest of the interface is mostly neutral without a strong hierarchy model.

## Product Goals

1. Make duplicate untitled chats easy to identify.
2. Make cleanup of low-value chats fast and safe.
3. Improve scanability of the sidebar without requiring users to open menus.
4. Strengthen contrast and hierarchy across navigation, sidebar, and empty-state surfaces.
5. Preserve the current workspace grouping model while making it operationally usable at larger conversation counts.

## Non-Goals

1. Replacing the workspace model.
2. Rewriting routing or page layout architecture.
3. Introducing a full-text search backend in the first phase.
4. Changing the message model or collaboration permissions model.

## UX Principles

1. Untitled chats are a system problem, not a user problem.
2. Repetitive cleanup must be converted into bulk or one-click cleanup.
3. Every conversation row should expose enough metadata to be identifiable without opening it.
4. Dangerous cleanup actions must be reversible or strongly scoped.
5. Visual hierarchy should rely on contrast, spacing, and consistent state colors rather than only borders and chrome.

## Proposed UX Changes

## Workstream 1: Fix Untitled Chat Proliferation

### 1.1 Delay named conversation creation

Current behavior creates a server conversation immediately with title `New Chat`.

Recommended behavior:

- Keep a client-side draft state before first meaningful message.
- Create the real conversation only when the first user message is sent, or when the user explicitly saves/stages it.
- If the user abandons the draft, no persistent `New Chat` record is created.

### 1.2 Replace static placeholder titles

If a persistent conversation must exist before the first message, use richer temporary labeling:

- `Untitled chat`
- `Untitled chat · 2m ago`
- `Untitled chat · Personal`

Avoid repeated literal `New Chat` rows with no differentiators.

### 1.3 Auto-title after first meaningful message

After the first user message:

- auto-generate the title from the opening user content
- truncate intelligently
- preserve a clear fallback for very short or empty content

Example:

- `Help me use "crucial conversations"`
- `Oil drilling year question`

## Workstream 2: Make Sidebar Rows Identifiable

### 2.1 Add metadata to each conversation row

Each row should display:

- title
- relative timestamp
- optional preview snippet of last user message or last message
- optional badges such as `Empty`, `Draft`, `Shared`, or workspace tag when useful

This allows users to distinguish ten untitled chats without opening each one.

### 2.2 Add explicit empty-chat labeling

Rows with no user or assistant messages should be visibly labeled:

- `Empty`
- lower emphasis than title, but clearly readable

### 2.3 Improve active and hover states

Conversation rows should have:

- stronger hover background
- clearer active-row contrast
- visible focus ring for keyboard navigation

## Workstream 3: Add Cleanup Tools

### 3.1 Sidebar search and filter

Add local filtering for loaded conversations:

- search by title
- search by preview snippet
- filter toggles for `All`, `Untitled`, `Empty`, `Mine`, and workspace scopes

This can be client-side in phase 1.

### 3.2 Sorting controls

Add a simple sort control:

- Most recent
- Oldest
- Title

Default remains `Most recent`.

### 3.3 Bulk selection mode

Add a dedicated selection mode for the sidebar:

- checkbox per row
- select all visible
- clear selection
- bulk delete
- bulk move to workspace

Do not overload the default browsing state with always-visible checkboxes. Use an explicit `Select` action in the sidebar header.

### 3.4 Cleanup shortcuts

Add scoped cleanup actions:

- `Delete empty chats`
- `Delete untitled empty chats`
- `Archive stale untitled chats`

These actions should present a count before confirmation.

### 3.5 Soft delete or undo

For bulk deletion:

- prefer soft delete plus a toast undo window
- if soft delete is not available, add a strong confirmation with count and selection summary

## Workstream 4: Rework Sidebar Structure

### 4.1 Create a proper sidebar header

The sidebar header should contain:

- `New Chat`
- `Search`
- `Select`
- workspace creation or workspace actions

The current `+W` control is too opaque. Replace it with a labeled affordance or icon-plus-tooltip pattern with clear semantics.

### 4.2 Separate conversations from saved queries

Saved queries should not visually compete with the conversation list.

Recommended layout:

- header actions
- conversation search/filter
- conversation groups
- saved shortcuts in a collapsed secondary section below the primary list

### 4.3 Improve workspace section headers

Workspace headers should show:

- workspace name
- conversation count
- collapse state
- workspace actions

This reduces ambiguity when several groups are present.

## Workstream 5: Visual Contrast and Hierarchy Remediation

### 5.1 Navigation contrast

Increase contrast for inactive top-nav labels on the dark header.

Acceptance target:

- inactive labels must be comfortably readable at a glance
- selected tab remains clearly distinct without making inactive tabs illegible

### 5.2 Sidebar surface hierarchy

Introduce clearer separation between:

- app shell background
- sidebar background
- active conversation row
- hover row
- workspace header
- saved-query section

### 5.3 Main panel and empty state

Strengthen contrast for:

- empty-state instructional text
- token usage text
- helper icons
- boundaries between message area and input region

### 5.4 Color system

Define a small semantic token set:

- primary action
- active selection
- hover surface
- muted text
- subtle border
- danger
- success

Do not continue mixing arbitrary blue, gray, and orange emphasis.

## Implementation Plan

## Phase 1: High-Value UX Relief

### Scope

- rename `New Chat` fallback to `Untitled chat`
- add row metadata: timestamp and empty-state badge
- add client-side sidebar search
- add filter for `Untitled` and `Empty`
- improve top-nav and secondary text contrast
- replace `+W` with a labeled workspace creation affordance

### Files likely affected

- [ChatPage.tsx](/Users/bharrington/Projects/redhat/chatui/chatplatform/web/src/pages/ChatPage.tsx)
- [GroupedConversationList.tsx](/Users/bharrington/Projects/redhat/chatui/chatplatform/web/src/components/GroupedConversationList.tsx)
- [ConversationContextMenu.tsx](/Users/bharrington/Projects/redhat/chatui/chatplatform/web/src/components/ConversationContextMenu.tsx)
- [SavedQueriesList.tsx](/Users/bharrington/Projects/redhat/chatui/chatplatform/web/src/components/SavedQueriesList.tsx)
- [Layout.tsx](/Users/bharrington/Projects/redhat/chatui/chatplatform/web/src/components/Layout.tsx)

### Acceptance criteria

1. No newly created row shows indistinguishable `New Chat`.
2. Users can filter to untitled or empty conversations in one interaction.
3. A user can distinguish two untitled chats without opening both.
4. Inactive top navigation labels are readable.

## Phase 2: Cleanup Operations

### Scope

- add selection mode
- add bulk delete and bulk move
- add cleanup actions for empty chats
- add confirmation summary and undo toast

### Acceptance criteria

1. A user can delete ten untitled empty chats in under ten seconds.
2. A user can review selection count before destructive action.
3. Bulk operations preserve workspace boundaries correctly.

## Phase 3: Draft-First Conversation Creation

### Scope

- keep new conversation client-side until first meaningful send
- create server conversation lazily
- auto-title from first message

### Acceptance criteria

1. Clicking `New Chat` without sending no longer creates persistent duplicate rows.
2. Sending the first message creates exactly one conversation with an informative title.
3. Refresh behavior remains predictable for saved drafts.

## Data and Backend Considerations

1. If bulk delete is implemented, add batch endpoints rather than N serial deletes from the client.
2. If auto-title is server-generated, define a deterministic fallback for empty or non-text starts.
3. Consider a conversation attribute such as `is_draft` or `message_count` to support filtering and safer cleanup.
4. If search must scale beyond the loaded list, add query parameters to conversation listing in a later phase.

## Testing Plan

## UX acceptance scenarios

1. User creates several chats accidentally and can identify which are empty without opening them.
2. User filters to `Untitled` and removes duplicates in bulk.
3. User creates a new chat, sends the first message, and sees the row auto-titled.
4. User distinguishes saved queries from actual conversations.
5. User can read inactive nav labels, token text, and empty-state instructions without strain.

## Frontend tests

1. Sidebar search filters by title and preview text.
2. `Empty` and `Untitled` filters work independently and together.
3. Selection mode supports select all visible, clear, and bulk delete enablement.
4. Draft-first creation does not persist a conversation before first send.
5. Auto-titling updates the row after first message creation.

## Browser tests

1. Create several chats and verify duplicate untitled rows do not accumulate before send.
2. Bulk-select untitled empty chats and delete them.
3. Filter the list to untitled chats and confirm only matching rows remain.
4. Validate keyboard navigation and focus visibility in the sidebar.

## Design Deliverables

1. Sidebar information architecture mockups for default, search, and selection modes.
2. Contrast-safe color tokens for shell, sidebar, rows, and helper text.
3. Conversation row spec covering title, preview, badges, timestamps, and states.
4. Bulk action bar spec for selection mode.

## Rollout Strategy

1. Ship visual contrast fixes and row metadata first.
2. Ship search and untitled/empty filters next.
3. Ship bulk cleanup actions after usage validation.
4. Ship draft-first creation and auto-titling once creation semantics are stable.

## Success Metrics

1. Reduction in conversations with title `New Chat` or `Untitled chat` older than 24 hours.
2. Reduction in average number of empty conversations per active user.
3. Increase in successful cleanup completion for users with more than 20 conversations.
4. Reduced time-to-target for selecting a specific conversation in usability testing.

## Recommendation

The highest-value path is:

1. stop creating indistinguishable rows
2. make remaining rows identifiable
3. add bulk cleanup
4. fix contrast and hierarchy so the interface is readable under normal use

Without those four changes, the product will continue to push operational clutter onto users and make routine sidebar maintenance unnecessarily expensive.
