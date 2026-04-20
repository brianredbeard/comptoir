# Help Documentation Design

Created: 2026-04-20

## Overview

Add a comprehensive in-app help system to the Chat Platform with two components: a dedicated `/help` page containing complete user documentation for all features, and contextual `?` tooltips placed next to key UI elements that link to the relevant help section.

## Architecture

### 1. Help Page (`/help`)

A full-page view using PatternFly's `PageSection` with a two-column layout:

- **Left column (~250px, sticky):** `JumpLinks` sidebar listing all documentation sections as anchor links. Scrolls with page context — the active section highlights as the user scrolls. **Admin-only sections must be conditionally rendered in the JumpLinks sidebar** — if the user is not in the `platform-admins` group, the "Administration" link must not appear.
- **Right column (fluid):** Scrollable content area. Each feature area is rendered as a `Card` with an `id` attribute for anchor linking. Cards use `TextContent` for prose, `TextList` for steps, and `DescriptionList` for reference tables.

Accessible from the sidebar navigation via a `?` icon link at the bottom of the nav list.

**Hash routing on mount:** Since this is an SPA, navigating to `/help#section-id` from another page will not auto-scroll on initial render. `HelpPage.tsx` must include a `useEffect` that checks `window.location.hash` on mount and calls `element.scrollIntoView()` once content has rendered.

### 2. Contextual Help Tooltips

Small `?` icon buttons (PatternFly `Button` variant="plain" with `OutlinedQuestionCircleIcon`) placed next to key UI elements. On click, they show a `Popover` with:
- 1-2 sentence description of the feature
- A "Learn more" link that navigates to `/help#section-id`

**Popover positioning:** Use `position="auto"` on all `Popover` instances. Tooltips appear in varied locations (nav bars, dropdowns, sticky footers) where hardcoding a direction like `"right"` would cause clipping or layout shifts in tighter UI areas.

### 3. Content Components

One TSX component per documentation section, composed into the main `HelpPage`. Each section uses PatternFly typography primitives (`TextContent`, `Text` variants, `TextList`, `TextListItem`) for consistent styling.

## Content Structure

### Sections (in display order)

| # | Section ID | Title | Audience |
|---|-----------|-------|----------|
| 1 | `getting-started` | Getting Started | All users |
| 2 | `conversations` | Conversations | All users |
| 3 | `models` | AI Models | All users |
| 4 | `file-attachments` | File Attachments | All users |
| 5 | `workspaces` | Workspaces | All users |
| 6 | `documents-rag` | Documents & Knowledge Retrieval | All users |
| 7 | `prompt-templates` | Prompt Templates | All users |
| 8 | `sharing-export` | Sharing & Export | All users |
| 9 | `saved-queries` | Saved Queries | All users |
| 10 | `feedback` | Feedback & Moderation | All users |
| 11 | `personal-access-tokens` | Personal Access Tokens | All users |
| 12 | `administration` | Administration | Admins only |
| 13 | `keyboard-shortcuts` | Keyboard Shortcuts | All users |
| 14 | `faq` | FAQ | All users |

### Section Content Detail

**Getting Started**
- Logging in via SSO (Keycloak OIDC)
- Creating your first conversation
- Navigating the sidebar (conversation list, workspace switcher, pages)
- Choosing an AI model
- Sending your first message

**Conversations**
- Creating a new conversation (New Chat button)
- Sending messages (text input, Enter to send, Shift+Enter for newline)
- Streaming responses (real-time token-by-token display)
- Inline commands: `/` to invoke prompt templates and saved queries, `#` to attach workspace documents for RAG context
- Insert mode: the "Insert" toggle injects messages into chat history as Assistant or System role without triggering an AI response (useful for seeding context)
- Draft persistence: unsent text is automatically saved as a local draft and restored when you return to the conversation
- Renaming conversations (context menu or inline edit)
- Deleting conversations (context menu with confirmation)
- Forking conversations (branch from any message)
- Conversation history (grouped by today, yesterday, this week, older)
- Moving conversations between workspaces

**AI Models**
- Model picker dropdown (how to switch models)
- Provider/model format (e.g., `openai/gpt-4`, `anthropic/claude-3`)
- Model availability (depends on admin-configured providers)
- Switching models mid-conversation

**File Attachments**
- Uploading files to messages (paperclip icon in chat input)
- Supported file types (PDF, DOCX, images, text files)
- File size limits
- Attachment status indicators (pending, processing, ready, error)
- How attachments enhance AI responses (RAG context)

**Workspaces**
- What workspaces are (collaborative spaces for organizing conversations)
- Creating a workspace
- Inviting members (search by email)
- Member roles: owner, admin, editor, viewer
- Managing members (add/remove, role changes)
- Moving conversations to/from workspaces
- Deleting a workspace

**Documents & Knowledge Retrieval**
- What document-based knowledge retrieval is (RAG)
- Uploading documents (Documents page)
- Supported document formats
- Ingestion status (pending, processing, ready, error)
- How documents enhance AI responses
- Deleting documents

**Prompt Templates**
- What prompt templates are (reusable message patterns with variables)
- Creating a template (name, content, variables)
- Variable types (text, textarea, select, number, date)
- Slash commands (`/command` to invoke templates in chat)
- Template versioning (updates create new versions)
- Enabling/disabling templates
- Using variables in the chat input

**Sharing & Export**
- Creating a shared link (public or authentication-required)
- Viewing shared conversations
- Revoking shared links
- Exporting conversations as Markdown
- Exporting conversations as JSON
- Exporting conversations as PDF
- Copying individual messages to clipboard

**Saved Queries**
- Saving a prompt as a shortcut
- Pinning saved queries to the sidebar
- Using saved queries from the sidebar
- Editing and deleting saved queries

**Feedback & Moderation**
- Upvoting and downvoting AI responses (thumbs up/down)
- Flagging inappropriate content (with reason selection)
- How flagged content is reviewed by administrators

**Personal Access Tokens**
- What PATs are (API tokens for programmatic access)
- Creating a token (name, scopes, expiration)
- Token security (shown once, cannot be retrieved later)
- Available scopes
- Revoking tokens
- Using tokens in API requests (`Authorization: Bearer cpat_...`)

**Administration** *(visible only to users in the `platform-admins` group)*
- **Provider Management:** Adding AI providers (OpenAI, Anthropic, vLLM, RamaLama), testing credentials, configuring models
- **Provider Wizard:** Step-by-step provider setup (type selection, credentials, test connection, configure models)
- **Model Management:** Enabling/disabling models, setting display names, context token limits, cost rates
- **User Management:** Viewing users, suspending/activating accounts, deleting users
- **Audit Log:** Viewing system activity (who did what, when)
- **Usage & Costs:** Token usage dashboard by user, workspace, cost center, model. CSV export. Date range filtering.
- **System Configuration:** Key-value configuration settings
- **Moderation Queue:** Reviewing flagged messages, resolving flags (dismiss, warn, action taken)

**Keyboard Shortcuts**
- Enter: send message
- Shift+Enter: newline without sending
- `/`: open slash command picker (prompt templates and saved queries)
- `#`: open document picker (attach workspace documents for RAG)
- ALT+Enter: add a message, file, or document to the conversation without sending to the AI (staging content)
- Insert toggle: inject message as Assistant/System role without AI response

**FAQ**
- "How do I change the AI model?" — Use the model picker dropdown in the chat header
- "Can I use multiple AI models in one conversation?" — Yes, switch models at any time
- "What happens when I fork a conversation?" — Creates a copy branching from the selected message
- "How do shared links work?" — Public links don't require login; auth-required links require SSO
- "What file types can I upload?" — PDF, DOCX, TXT, images, and more
- "How do I create a slash command?" — Create a prompt template; the command is auto-generated from the name
- "What are personal access tokens for?" — Programmatic API access without browser sessions
- "Who can access the admin panel?" — Users in the `platform-admins` Keycloak group

## Contextual Tooltip Placement

| UI Element | Component File | Section Link |
|-----------|---------------|-------------|
| Model picker dropdown | `ChatPage.tsx` | `#models` |
| Workspace switcher | `WorkspaceSwitcher.tsx` | `#workspaces` |
| Attachment upload button | `ChatInput.tsx` | `#file-attachments` |
| Prompt template editor | `PromptsPage.tsx` | `#prompt-templates` |
| Share option | `ConversationContextMenu.tsx` | `#sharing-export` |
| Document upload area | `DocumentsPage.tsx` | `#documents-rag` |
| PAT create form | `TokensPage.tsx` | `#personal-access-tokens` |
| Chat input area (insert mode) | `ChatInput.tsx` | `#conversations` |
| Provider wizard | `AdminPage.tsx` | `#administration` |
| Usage dashboard | `AdminPage.tsx` (Usage tab) | `#administration` |

## Files

### New Files

| File | Purpose |
|------|---------|
| `web/src/pages/HelpPage.tsx` | Main help page with JumpLinks layout and all sections |
| `web/src/components/help/HelpTooltip.tsx` | Reusable contextual `?` popover component |

### Modified Files

| File | Change |
|------|--------|
| `web/src/App.tsx` | Add `/help` route |
| `web/src/components/Layout.tsx` | Add Help link to sidebar navigation |
| `web/src/pages/ChatPage.tsx` | Add HelpTooltip next to model picker |
| `web/src/components/WorkspaceSwitcher.tsx` | Add HelpTooltip |
| `web/src/components/ChatInput.tsx` | Add HelpTooltip next to attachment button |
| `web/src/pages/PromptsPage.tsx` | Add HelpTooltip |
| `web/src/components/ConversationContextMenu.tsx` | Add HelpTooltip near share option |
| `web/src/pages/DocumentsPage.tsx` | Add HelpTooltip |
| `web/src/pages/TokensPage.tsx` | Add HelpTooltip |
| `web/src/pages/AdminPage.tsx` | Add HelpTooltip to provider and usage sections |

## Design Decisions

- **Single page with JumpLinks** over tabs — keeps all content discoverable in one scroll, matches PatternFly documentation patterns
- **TSX with PatternFly primitives** over Markdown — normative for PatternFly applications, provides consistent typography and layout
- **Admin section conditionally rendered** — uses the existing `useAuth` hook to check for `platform-admins` group membership, hides admin docs from regular users
- **HelpTooltip as a reusable component** — accepts `sectionId` and `description` props, renders a `?` icon with a `Popover` (position="auto") containing the description and a "Learn more" link to `/help#sectionId`
- **Hash scroll on mount** — `useEffect` in HelpPage checks `window.location.hash` and calls `scrollIntoView()` to handle SPA navigation with fragment identifiers
- **JumpLinks mirrors content visibility** — admin-only content sections and their corresponding JumpLinks entries share the same conditional render guard
- **FAQ uses ExpandableSection** — PatternFly's accordion pattern for progressive disclosure of Q&A content
- **Content is inline, not fetched** — documentation is part of the build. No runtime content loading, no CMS. Simple and reliable.

## Out of Scope

- Search/filter within help content (can be added later)
- Multilingual/i18n documentation
- Video tutorials or animated walkthroughs
- API reference documentation (covered by OpenAPI spec at `/api/v1/openapi.json`)
- MCP server management documentation (admin-level, low usage)
