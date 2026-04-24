import { useEffect } from 'react';
import {
  PageSection,
  Card,
  CardBody,
  JumpLinks,
  JumpLinksItem,
  ExpandableSection,
  Label,
} from '@patternfly/react-core';
import { useAuth } from '../auth/AuthProvider';
import { useCapabilities } from '../contexts/CapabilitiesProvider';

export function HelpPage(): React.JSX.Element {
  const { user } = useAuth();
  const { capabilities } = useCapabilities();
  const isAdmin = user?.groups?.includes('platform-admins');
  const isLocalMode = capabilities?.Collaboration === false;

  // Handle hash fragment scrolling on mount
  useEffect(() => {
    const hash = window.location.hash;
    if (hash) {
      const elementId = hash.substring(1);
      const element = document.getElementById(elementId);
      if (element) {
        setTimeout(() => {
          element.scrollIntoView({ behavior: 'smooth' });
        }, 100);
      }
    }
  }, []);

  return (
    <PageSection style={{ padding: '2rem' }}>
      <div style={{ display: 'flex', gap: '2rem' }}>
        {/* JumpLinks Sidebar */}
        <div style={{ width: '250px', flexShrink: 0, position: 'sticky', top: '2rem', alignSelf: 'flex-start', maxHeight: 'calc(100vh - 4rem)', overflowY: 'auto' }}>
          <JumpLinks
            isVertical
            label="Help Topics"
          >
            <JumpLinksItem href="#getting-started">Getting Started</JumpLinksItem>
            <JumpLinksItem href="#conversations">Conversations</JumpLinksItem>
            <JumpLinksItem href="#models">AI Models</JumpLinksItem>
            <JumpLinksItem href="#file-attachments">File Attachments</JumpLinksItem>
            <JumpLinksItem href="#workspaces">Workspaces</JumpLinksItem>
            <JumpLinksItem href="#documents-rag">Documents & RAG</JumpLinksItem>
            <JumpLinksItem href="#prompt-templates">Prompt Templates</JumpLinksItem>
            <JumpLinksItem href="#sharing-export">Sharing & Export</JumpLinksItem>
            <JumpLinksItem href="#saved-queries">Saved Queries</JumpLinksItem>
            <JumpLinksItem href="#feedback">Feedback</JumpLinksItem>
            <JumpLinksItem href="#personal-access-tokens">Personal Access Tokens</JumpLinksItem>
            {isAdmin && (
              <JumpLinksItem href="#administration">Administration</JumpLinksItem>
            )}
            <JumpLinksItem href="#keyboard-shortcuts">Keyboard Shortcuts</JumpLinksItem>
            <JumpLinksItem href="#faq">FAQ</JumpLinksItem>
          </JumpLinks>
        </div>

        {/* Content Area */}
        <div id="help-content" style={{ flex: 1, minWidth: 0 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: '1rem' }}>
            <h1>Help & Documentation</h1>
            {isLocalMode && (
              <Label color="blue">LOCAL Mode - Single User</Label>
            )}
          </div>
          <p style={{ color: 'var(--pf-t--global--text--color--subtle)', marginTop: '0.5rem' }}>
            {isLocalMode
              ? 'Single-user deployment with local authentication. For team features, see STANDARD mode deployment.'
              : 'Complete guide to using the Chat Platform.'}
          </p>

          {/* Getting Started */}
          <Card id="getting-started" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Getting Started</h2>
              <p>Welcome to the Chat Platform. Here's how to get started:</p>

              <h3 style={{ marginTop: '1.5rem' }}>Logging In</h3>
              <p>
                {isLocalMode
                  ? 'Use your local username and password to sign in. The default admin account is username "admin" with password "admin" (change after first login).'
                  : 'Click the "Sign in with Keycloak" button to authenticate via your organization\'s SSO provider.'}
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Your First Conversation</h3>
              <ul>
                <li>Click the "New Chat" button in the sidebar</li>
                <li>Choose an AI model from the model picker dropdown</li>
                <li>Type your message in the chat input</li>
                <li>Press Enter to send (Shift+Enter for newline)</li>
              </ul>

              <h3 style={{ marginTop: '1.5rem' }}>Navigation</h3>
              <p>
                Use the top navigation bar to access: Chat, Documents, Prompts, Tokens, and Admin (if you're an administrator).
                Your conversation history appears in the left sidebar, grouped by date.
              </p>
            </CardBody>
          </Card>

          {/* Conversations */}
          <Card id="conversations" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Conversations</h2>

              <h3 style={{ marginTop: '1.5rem' }}>Creating & Sending Messages</h3>
              <p>
                Click "New Chat" to start a conversation. Type your message and press Enter to send.
                Messages stream in real-time as the AI generates them token by token.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Advanced Input Features</h3>
              <ul>
                <li><strong>/</strong> (slash): Open slash command picker to insert prompt templates or saved queries</li>
                <li><strong>#</strong> (hash): Open document picker to attach workspace documents for RAG context</li>
                <li><strong>@</strong> (at): Open MCP tool picker to reference available tools</li>
                <li><strong>ALT+Enter</strong>: Add a message, file, or document without sending to the AI (staging content)</li>
                <li><strong>Insert toggle</strong>: Inject messages into chat history as Assistant or System role without triggering an AI response (useful for seeding context)</li>
                <li><strong>Draft persistence</strong>: Unsent text is automatically saved and restored when you return to the conversation</li>
              </ul>

              <h3 style={{ marginTop: '1.5rem' }}>Managing Conversations</h3>
              <ul>
                <li><strong>Rename</strong>: Click the ⋯ menu next to a conversation and select "Rename"</li>
                <li><strong>Delete</strong>: Click ⋯ → "Delete" (confirmation required)</li>
                <li><strong>Fork</strong>: Create a branch from any message — useful for exploring different conversation paths</li>
                <li><strong>Move to workspace</strong>: Transfer a conversation to a collaborative workspace</li>
              </ul>
            </CardBody>
          </Card>

          {/* AI Models */}
          <Card id="models" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>AI Models</h2>
              <p>
                Use the model picker dropdown in the chat header to select an AI model. Available models depend on
                which providers your administrator has configured.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Model Format</h3>
              <p>
                Models are displayed as <code>provider/model</code> (e.g., <code>openai/gpt-4</code>, <code>anthropic/claude-3</code>).
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Switching Models</h3>
              <p>
                You can switch models at any time during a conversation. The new model will continue from the existing message history.
              </p>
            </CardBody>
          </Card>

          {/* File Attachments */}
          <Card id="file-attachments" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>File Attachments</h2>
              <p>
                Upload files to your messages by clicking the paperclip icon in the chat input.
                Attachments provide additional context for AI responses.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Supported File Types</h3>
              <p>
                PDF, DOCX, TXT, images (PNG, JPG, GIF), and more. The system automatically extracts text content.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Attachment Status</h3>
              <ul>
                <li><strong>Pending</strong>: Uploaded, waiting to be processed</li>
                <li><strong>Processing</strong>: Text extraction in progress</li>
                <li><strong>Ready</strong>: Available for RAG context in AI responses</li>
                <li><strong>Error</strong>: Processing failed (unsupported format or corruption)</li>
              </ul>
            </CardBody>
          </Card>

          {/* Workspaces */}
          <Card id="workspaces" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Workspaces</h2>
              <p>
                Workspaces are collaborative spaces for organizing conversations with team members.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Creating a Workspace</h3>
              <p>
                Click the workspace switcher in the sidebar and select "Create Workspace". Give it a name and optional description.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Member Roles</h3>
              <dl style={{ display: 'grid', gridTemplateColumns: 'auto 1fr', gap: '0.5rem 1rem', marginTop: '1rem' }}>
                <dt><strong>Owner</strong></dt>
                <dd>Full control, can delete workspace</dd>
                <dt><strong>Admin</strong></dt>
                <dd>Manage members, edit settings</dd>
                <dt><strong>Editor</strong></dt>
                <dd>Create and edit conversations</dd>
                <dt><strong>Viewer</strong></dt>
                <dd>Read-only access</dd>
              </dl>

              <h3 style={{ marginTop: '1.5rem' }}>Inviting Members</h3>
              <p>
                From the workspace settings, search for users by email and assign them a role.
              </p>
            </CardBody>
          </Card>

          {/* Documents & RAG */}
          <Card id="documents-rag" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Documents & Knowledge Retrieval</h2>
              <p>
                Upload documents to provide background knowledge for AI responses (RAG - Retrieval-Augmented Generation).
                Documents are ingested, chunked, and embedded for semantic search.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Uploading Documents</h3>
              <p>
                Navigate to the Documents page and click "Upload Document". Select your workspace and choose a file.
                The system will process it automatically.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Using Documents in Chat</h3>
              <p>
                Type <code>#</code> in the chat input to open the document picker. Select documents to attach them
                to your message for RAG context.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Ingestion Status</h3>
              <p>
                Check the Documents page to see ingestion status. "Ready" documents are available for RAG.
                Processing typically takes a few seconds.
              </p>
            </CardBody>
          </Card>

          {/* Prompt Templates */}
          <Card id="prompt-templates" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Prompt Templates</h2>
              <p>
                Create reusable message patterns with variables. Templates can be invoked via slash commands.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Creating a Template</h3>
              <ul>
                <li>Navigate to the Prompts page</li>
                <li>Click "Create Prompt Template"</li>
                <li>Enter a name (e.g., "Code Review")</li>
                <li>Write the content with variables: <code>{'Please review {{code}}'}</code></li>
                <li>Define variables with types: text, textarea, select, number, date</li>
                <li>The slash command is auto-generated from the name (e.g., <code>/code-review</code>)</li>
              </ul>

              <h3 style={{ marginTop: '1.5rem' }}>Using Slash Commands</h3>
              <p>
                Type <code>/</code> in the chat input to see available commands. Select one, fill in the variables,
                and the expanded template is inserted.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Versioning</h3>
              <p>
                Updating a template creates a new version. The version history is preserved.
              </p>
            </CardBody>
          </Card>

          {/* Sharing & Export */}
          <Card id="sharing-export" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Sharing & Export</h2>

              <h3 style={{ marginTop: '1.5rem' }}>Creating Shared Links</h3>
              <p>
                Click the ⋯ menu on a conversation and select "Share". Choose between:
              </p>
              <ul>
                <li><strong>Public link</strong>: Anyone with the link can view (no login required)</li>
                <li><strong>Authentication required</strong>: Viewer must log in via SSO to access</li>
              </ul>

              <h3 style={{ marginTop: '1.5rem' }}>Exporting Conversations</h3>
              <p>Download conversations in three formats:</p>
              <ul>
                <li><strong>Markdown</strong>: Plain text with formatting, great for documentation</li>
                <li><strong>JSON</strong>: Structured data for programmatic access</li>
                <li><strong>PDF</strong>: Print-ready document</li>
              </ul>

              <h3 style={{ marginTop: '1.5rem' }}>Copying Messages</h3>
              <p>
                Click the copy icon on any message to copy it to your clipboard.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Revoking Shared Links</h3>
              <p>
                View active shared links in the conversation menu. Click "Revoke" to disable access.
              </p>
            </CardBody>
          </Card>

          {/* Saved Queries */}
          <Card id="saved-queries" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Saved Queries</h2>
              <p>
                Save frequently-used prompts as shortcuts for quick access.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Saving a Prompt</h3>
              <p>
                After typing a message, click the bookmark icon to save it as a query. Give it a name.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Using Saved Queries</h3>
              <p>
                Pinned queries appear in the sidebar. Click one to insert it into the chat input.
                You can also access saved queries via the <code>/</code> slash command picker.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Managing Saved Queries</h3>
              <p>
                Edit or delete saved queries from your user profile or the sidebar context menu.
              </p>
            </CardBody>
          </Card>

          {/* Feedback */}
          <Card id="feedback" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Feedback & Moderation</h2>

              <h3 style={{ marginTop: '1.5rem' }}>Voting on Responses</h3>
              <p>
                Use the thumbs up/down icons on AI messages to provide feedback. Votes help improve model quality.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Flagging Content</h3>
              <p>
                If you encounter inappropriate, harmful, or inaccurate content, click the flag icon and select a reason.
                Flagged messages are sent to the moderation queue for administrator review.
              </p>
            </CardBody>
          </Card>

          {/* Personal Access Tokens */}
          <Card id="personal-access-tokens" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Personal Access Tokens</h2>
              <p>
                Create API tokens for programmatic access to the Chat Platform without browser sessions.
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Creating a Token</h3>
              <ul>
                <li>Navigate to the Tokens page</li>
                <li>Click "Create Token"</li>
                <li>Enter a name and select scopes (read, write, admin)</li>
                <li>Optionally set an expiration (days until the token expires)</li>
                <li>Copy the token immediately — it's shown only once</li>
              </ul>

              <h3 style={{ marginTop: '1.5rem' }}>Using Tokens</h3>
              <p>
                Include the token in API requests: <code>Authorization: Bearer cpat_...</code>
              </p>

              <h3 style={{ marginTop: '1.5rem' }}>Security</h3>
              <p>
                Treat tokens like passwords. If compromised, revoke the token immediately from the Tokens page.
              </p>
            </CardBody>
          </Card>

          {/* Administration */}
          {isAdmin && (
            <Card id="administration" style={{ marginTop: '2rem' }}>
              <CardBody>
                <h2>Administration</h2>
                <p>
                  Platform administrators can manage providers, models, users, and view audit logs.
                </p>

                <h3 style={{ marginTop: '1.5rem' }}>Provider Management</h3>
                <p>Add AI providers (OpenAI, Anthropic, vLLM, RamaLama) via the Provider Wizard:</p>
                <ul>
                  <li>Select provider type</li>
                  <li>Enter credentials (API keys, endpoints)</li>
                  <li>Test connection to verify credentials</li>
                  <li>Configure which models to enable</li>
                </ul>

                <h3 style={{ marginTop: '1.5rem' }}>Model Configuration</h3>
                <p>
                  Enable/disable models, set display names, configure max context tokens, and set cost rates for usage tracking.
                </p>

                <h3 style={{ marginTop: '1.5rem' }}>User Management</h3>
                <p>
                  View all users, suspend or activate accounts, delete users. User accounts are created automatically on first SSO login.
                </p>

                <h3 style={{ marginTop: '1.5rem' }}>Audit Log</h3>
                <p>
                  View system activity logs showing who performed what actions and when. Filter by user, action, resource type, and date range.
                </p>

                <h3 style={{ marginTop: '1.5rem' }}>Usage & Costs</h3>
                <p>
                  Track token usage and costs by user, workspace, cost center, or model. Export data as CSV for analysis.
                  Set monthly budgets for users and receive warnings when approaching limits.
                </p>

                <h3 style={{ marginTop: '1.5rem' }}>Moderation Queue</h3>
                <p>
                  Review flagged messages. Resolve flags with actions: dismiss, warn, or take action.
                </p>
              </CardBody>
            </Card>
          )}

          {/* Keyboard Shortcuts */}
          <Card id="keyboard-shortcuts" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Keyboard Shortcuts</h2>
              <dl style={{ display: 'grid', gridTemplateColumns: 'auto 1fr', gap: '0.5rem 2rem', marginTop: '1rem' }}>
                <dt><strong>Enter</strong></dt>
                <dd>Send message</dd>
                <dt><strong>Shift+Enter</strong></dt>
                <dd>Newline without sending</dd>
                <dt><strong>ALT+Enter</strong></dt>
                <dd>Add message/file/document without sending (staging)</dd>
                <dt><strong>/</strong></dt>
                <dd>Open slash command picker</dd>
                <dt><strong>#</strong></dt>
                <dd>Open document picker</dd>
                <dt><strong>@</strong></dt>
                <dd>Open MCP tool picker</dd>
              </dl>
            </CardBody>
          </Card>

          {/* FAQ */}
          <Card id="faq" style={{ marginTop: '2rem' }}>
            <CardBody>
              <h2>Frequently Asked Questions</h2>

              <ExpandableSection toggleText="How do I change the AI model?" style={{ marginTop: '1rem' }}>
                <p>
                  Use the model picker dropdown in the chat header. Click it to see all available models and select one.
                  You can switch models at any time during a conversation.
                </p>
              </ExpandableSection>

              <ExpandableSection toggleText="Can I use multiple AI models in one conversation?" style={{ marginTop: '0.5rem' }}>
                <p>
                  Yes! Switch models at any point. The new model will continue from the existing message history.
                  This is useful for comparing model responses or using different models for different tasks.
                </p>
              </ExpandableSection>

              <ExpandableSection toggleText="What happens when I fork a conversation?" style={{ marginTop: '0.5rem' }}>
                <p>
                  Forking creates a new conversation that branches from a specific message in the original conversation.
                  The fork includes all messages up to that point. Both conversations remain independent after forking.
                </p>
              </ExpandableSection>

              <ExpandableSection toggleText="How do shared links work?" style={{ marginTop: '0.5rem' }}>
                <p>
                  Public shared links allow anyone with the URL to view the conversation without logging in.
                  Authentication-required links require the viewer to sign in via SSO before accessing the conversation.
                  You can revoke any shared link at any time.
                </p>
              </ExpandableSection>

              <ExpandableSection toggleText="What file types can I upload?" style={{ marginTop: '0.5rem' }}>
                <p>
                  The platform supports PDF, DOCX, TXT, images (PNG, JPG, GIF), and other common formats.
                  Text is automatically extracted for RAG context. Check the file attachment status indicator to see if processing succeeded.
                </p>
              </ExpandableSection>

              <ExpandableSection toggleText="How do I create a slash command?" style={{ marginTop: '0.5rem' }}>
                <p>
                  Create a prompt template from the Prompts page. The slash command is automatically generated from the template name.
                  For example, a template named "Code Review Helper" becomes <code>/code-review-helper</code>.
                  Enable the template to make its command available in chat.
                </p>
              </ExpandableSection>

              <ExpandableSection toggleText="What are personal access tokens for?" style={{ marginTop: '0.5rem' }}>
                <p>
                  Personal Access Tokens (PATs) allow programmatic API access without browser sessions.
                  Use them for scripts, automation, or third-party integrations. Each token can have limited scopes
                  and an optional expiration date.
                </p>
              </ExpandableSection>

              <ExpandableSection toggleText="Who can access the admin panel?" style={{ marginTop: '0.5rem' }}>
                <p>
                  Only users in the <code>platform-admins</code> Keycloak group can access the Admin page.
                  Contact your system administrator if you need admin access.
                </p>
              </ExpandableSection>
            </CardBody>
          </Card>
        </div>
      </div>
    </PageSection>
  );
}
