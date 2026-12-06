import { useState, useRef, useEffect, useCallback } from 'react';
import {
  TextArea,
  Button,
  Flex,
  FlexItem,
  ToggleGroup,
  ToggleGroupItem,
  Switch,
} from '@patternfly/react-core';
import { PaperPlaneIcon, PaperclipIcon } from '@patternfly/react-icons';
import { Attachment, attachmentsApi } from '../api/attachments';
import { api } from '../api/client';
import { AttachmentChips } from './AttachmentChips';
import { DocumentPicker } from './DocumentPicker';
import { SlashCommandPicker } from './SlashCommandPicker';
import { ToolPicker } from './ToolPicker';
import { VariableForm } from './VariableForm';
import { Document, documentsApi } from '../api/documents';
import { AvailableTool, mcpApi } from '../api/mcp';
import { PromptTemplate, promptsApi } from '../api/prompts';
import { useAlerts } from '../contexts/AlertProvider';
import { HelpPopover } from './help/HelpPopover';

interface ChatInputProps {
  conversationId?: string;
  workspaceId?: string;
  onSend: (content: string, attachmentIds?: string[]) => void;
  onInsert?: (content: string, role: string) => void;
  disabled?: boolean;
  prefillContent?: string;
  onPrefillConsumed?: () => void;
}

export function ChatInput({ conversationId, workspaceId, onSend, onInsert, disabled, prefillContent, onPrefillConsumed }: ChatInputProps): React.JSX.Element {
  const { addAlert } = useAlerts();
  const [content, setContent] = useState('');
  const [insertMode, setInsertMode] = useState(false);
  const [role, setRole] = useState<'user' | 'assistant' | 'system'>('user');
  const [attachments, setAttachments] = useState<Attachment[]>([]);
  const [uploading, setUploading] = useState<string[]>([]);
  const [isDragging, setIsDragging] = useState(false);
  const [showDocPicker, setShowDocPicker] = useState(false);
  const [docPickerFilter, setDocPickerFilter] = useState('');
  const [docPickerPosition, setDocPickerPosition] = useState({ top: 0, left: 0, maxHeight: 320 });
  const [cachedDocs, setCachedDocs] = useState<Document[] | null>(null);
  const [showSlashPicker, setShowSlashPicker] = useState(false);
  const [slashFilter, setSlashFilter] = useState('');
  const [slashPosition, setSlashPosition] = useState({ top: 0, left: 0, maxHeight: 320 });
  const [cachedCommands, setCachedCommands] = useState<PromptTemplate[] | null>(null);
  const [cachedSavedQueries, setCachedSavedQueries] = useState<Array<{ id: string; name: string; content: string }> | null>(null);
  const [showToolPicker, setShowToolPicker] = useState(false);
  const [toolFilter, setToolFilter] = useState('');
  const [toolPosition, setToolPosition] = useState({ top: 0, left: 0, maxHeight: 320 });
  const [cachedTools, setCachedTools] = useState<AvailableTool[] | null>(null);
  const [pendingTemplate, setPendingTemplate] = useState<PromptTemplate | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const textAreaRef = useRef<HTMLTextAreaElement>(null);
  const debounceTimerRef = useRef<number | null>(null);
  const draftSaveTimerRef = useRef<number | null>(null);

  // Restore draft on mount
  useEffect(() => {
    if (!conversationId) return;
    setContent('');
    try {
      const saved = localStorage.getItem(`chatplatform-draft-${conversationId}`);
      if (saved) setContent(saved);
    } catch {
      // localStorage not available in test environment
    }
  }, [conversationId]);

  // Handle prefill content from saved queries
  useEffect(() => {
    if (prefillContent) {
      setContent(prefillContent);
      onPrefillConsumed?.();
    }
  }, [prefillContent, onPrefillConsumed]);

  // Save draft on content change (debounced)
  useEffect(() => {
    if (!conversationId) return;

    if (draftSaveTimerRef.current) {
      clearTimeout(draftSaveTimerRef.current);
    }

    draftSaveTimerRef.current = window.setTimeout(() => {
      try {
        if (content.trim()) {
          localStorage.setItem(`chatplatform-draft-${conversationId}`, content);
        } else {
          localStorage.removeItem(`chatplatform-draft-${conversationId}`);
        }
      } catch {
        // localStorage not available in test environment
      }
    }, 500);

    return () => {
      if (draftSaveTimerRef.current) {
        clearTimeout(draftSaveTimerRef.current);
      }
    };
  }, [content, conversationId]);

  const handleSend = (): void => {
    const trimmed = content.trim();
    if (!trimmed) return;
    const attachmentIds = attachments.map(a => a.id);
    onSend(trimmed, attachmentIds.length > 0 ? attachmentIds : undefined);
    setContent('');
    setAttachments([]);
    // Clear draft after successful send
    if (conversationId) {
      try {
        localStorage.removeItem(`chatplatform-draft-${conversationId}`);
      } catch {
        // localStorage not available
      }
    }
  };

  const handleInsert = (): void => {
    const trimmed = content.trim();
    if (!trimmed) return;
    onInsert?.(trimmed, role);
    setContent('');
  };

  const handleFileSelect = useCallback(async (files: FileList | null): Promise<void> => {
    if (!files || !conversationId) return;

    for (let i = 0; i < files.length; i++) {
      const file = files[i];
      const tempId = crypto.randomUUID();
      setUploading(prev => [...prev, tempId]);

      try {
        const att = await attachmentsApi.upload(conversationId, file);
        setAttachments(prev => [...prev, att]);
      } catch (err) {
        const errorMessage = err instanceof Error ? err.message : 'Upload failed';
        addAlert('danger', `Failed to upload ${file.name}: ${errorMessage}`);
      } finally {
        setUploading(prev => prev.filter(id => id !== tempId));
      }
    }
  }, [conversationId]);

  const handleUploadClick = (): void => {
    fileInputRef.current?.click();
  };

  const handlePaste = async (e: React.ClipboardEvent): Promise<void> => {
    const items = e.clipboardData?.items;
    if (!items || !conversationId) return;

    for (let i = 0; i < items.length; i++) {
      const item = items[i];
      if (item.kind === 'file') {
        e.preventDefault();
        const file = item.getAsFile();
        if (file) {
          // Name pasted images with correct extension based on MIME type
          let filename = file.name;
          if (file.type.startsWith('image/')) {
            const ext = file.type === 'image/jpeg' ? 'jpg'
              : file.type === 'image/png' ? 'png'
              : file.type === 'image/gif' ? 'gif'
              : file.type === 'image/webp' ? 'webp'
              : 'png';
            filename = `pasted-image-${Date.now()}.${ext}`;
          }
          const renamedFile = new File([file], filename, { type: file.type });
          await handleFileSelect([renamedFile] as unknown as FileList);
        }
      }
    }
  };

  const handleDragOver = (e: React.DragEvent): void => {
    e.preventDefault();
    setIsDragging(true);
  };

  const handleDragLeave = (): void => {
    setIsDragging(false);
  };

  const handleDrop = async (e: React.DragEvent): Promise<void> => {
    e.preventDefault();
    setIsDragging(false);
    await handleFileSelect(e.dataTransfer.files);
  };

  const handleRemoveAttachment = async (id: string): Promise<void> => {
    if (!conversationId) return;
    try {
      await attachmentsApi.delete(conversationId, id);
      setAttachments(prev => prev.filter(a => a.id !== id));
    } catch (err) {
      console.error('Delete attachment failed:', err);
    }
  };

  const handleToggleMode = async (id: string, newMode: 'full' | 'rag'): Promise<void> => {
    if (!conversationId) return;
    try {
      await attachmentsApi.updateMode(conversationId, id, newMode);
      setAttachments(prev => prev.map(a => a.id === id ? { ...a, mode: newMode } : a));
    } catch (err) {
      console.error('Update mode failed:', err);
    }
  };

  const handleDocumentSelect = async (doc: Document): Promise<void> => {
    setShowDocPicker(false);
    setDocPickerFilter('');

    // Remove the #filter text from input
    const beforeHash = content.substring(0, content.lastIndexOf('#'));
    setContent(beforeHash);

    // Create attachment from workspace document
    if (!conversationId) return;

    const att: Attachment = {
      id: doc.id,
      conversation_id: conversationId,
      filename: doc.filename,
      mime_type: doc.mime_type,
      size_bytes: doc.size_bytes,
      storage_path: '',
      category: 'text',
      mode: 'rag',
      created_at: doc.created_at,
      url: `/api/v1/documents/${doc.id}`,
    };

    setAttachments(prev => [...prev, att]);
  };

  const handleToolSelect = (tool: AvailableTool): void => {
    setShowToolPicker(false);
    setToolFilter('');

    // Replace @filter text with @tool_name reference
    const beforeAt = content.substring(0, content.lastIndexOf('@'));
    setContent(beforeAt + `@${tool.name} `);
  };

  const handleSlashCommandSelect = (template: PromptTemplate): void => {
    setShowSlashPicker(false);
    setSlashFilter('');

    // If template has variables, show variable form
    if (template.variables && template.variables.length > 0) {
      setPendingTemplate(template);
      return;
    }

    // No variables — replace slash command with template content, preserve anything before
    const slashIndex = content.indexOf('/');
    const beforeSlash = slashIndex > 0 ? content.substring(0, slashIndex) : '';
    setContent(beforeSlash + template.content);
  };

  const handleVariableFormSubmit = (filledContent: string): void => {
    setPendingTemplate(null);
    setContent(filledContent);
  };

  const handleVariableFormCancel = (): void => {
    setPendingTemplate(null);
  };

  const handleContentChange = useCallback((_e: unknown, val: string): void => {
    setContent(val);

    // Clear existing debounce timer
    if (debounceTimerRef.current !== null) {
      clearTimeout(debounceTimerRef.current);
    }

    // Detect / command at position 0
    if (val.startsWith('/') && val.length > 1) {
      const afterSlash = val.substring(1);

      // Only trigger if no space after slash (still typing command)
      if (!afterSlash.includes(' ')) {
        setSlashFilter(afterSlash);

        // Fetch commands once if not cached
        if (cachedCommands === null) {
          promptsApi.listCommands()
            .then(cmds => setCachedCommands(cmds))
            .catch(err => console.error('Failed to load commands:', err));
        }

        // Fetch saved queries for /saved
        if (afterSlash.toLowerCase().startsWith('saved') && cachedSavedQueries === null) {
          api.listSavedQueries()
            .then(result => setCachedSavedQueries(result.queries || []))
            .catch(err => console.error('Failed to load saved queries:', err));
        }

        // Debounce the picker display and position calculation (200ms)
        debounceTimerRef.current = window.setTimeout(() => {
          setShowSlashPicker(true);

          // Calculate position from textarea (fixed, always above to avoid blocking input)
          if (textAreaRef.current) {
            const rect = textAreaRef.current.getBoundingClientRect();
            const availableAbove = rect.top - 8; // 8px margin from top edge
            setSlashPosition({
              top: rect.top,
              left: Math.max(0, Math.min(rect.left, window.innerWidth - 320)),
              maxHeight: Math.max(0, Math.min(320, availableAbove)),
            });
          }
        }, 200);

        // Don't show doc picker while slash picker is active
        setShowDocPicker(false);
        return;
      } else {
        setShowSlashPicker(false);
      }
    } else {
      setShowSlashPicker(false);
    }

    // Detect # command with debounce (only if not showing slash picker)
    if (workspaceId && val.includes('#') && !showSlashPicker) {
      const lastHashIndex = val.lastIndexOf('#');
      const afterHash = val.substring(lastHashIndex + 1);

      // Show picker if # is followed by optional filter text (no spaces yet)
      if (!afterHash.includes(' ')) {
        setDocPickerFilter(afterHash);

        // Fetch documents once if not cached
        if (cachedDocs === null) {
          documentsApi.list(workspaceId)
            .then(docs => setCachedDocs(docs.filter(d => d.status === 'ready')))
            .catch(err => console.error('Failed to load documents:', err));
        }

        // Debounce the picker display and position calculation (200ms)
        debounceTimerRef.current = window.setTimeout(() => {
          setShowDocPicker(true);

          // Calculate position from textarea (fixed, always above to avoid blocking input)
          if (textAreaRef.current) {
            const rect = textAreaRef.current.getBoundingClientRect();
            const availableAbove = rect.top - 8;
            setDocPickerPosition({
              top: rect.top,
              left: Math.max(0, Math.min(rect.left, window.innerWidth - 320)),
              maxHeight: Math.max(0, Math.min(320, availableAbove)),
            });
          }
        }, 200);
      } else {
        setShowDocPicker(false);
      }
    } else if (!showSlashPicker) {
      setShowDocPicker(false);
    }

    // Detect @ command with debounce (workspace required)
    if (workspaceId && val.includes('@') && !showSlashPicker) {
      const lastAtIndex = val.lastIndexOf('@');
      const afterAt = val.substring(lastAtIndex + 1);

      // Show picker if @ is followed by optional filter text (no spaces yet)
      if (!afterAt.includes(' ')) {
        setToolFilter(afterAt);

        // Fetch tools once if not cached
        if (cachedTools === null) {
          mcpApi.listAvailableTools(workspaceId)
            .then(tools => setCachedTools(tools))
            .catch(err => console.error('Failed to load MCP tools:', err));
        }

        // Debounce the picker display and position calculation (200ms)
        debounceTimerRef.current = window.setTimeout(() => {
          setShowToolPicker(true);

          // Calculate position from textarea
          if (textAreaRef.current) {
            const rect = textAreaRef.current.getBoundingClientRect();
            const availableAbove = rect.top - 8;
            setToolPosition({
              top: rect.top,
              left: Math.max(0, Math.min(rect.left, window.innerWidth - 320)),
              maxHeight: Math.max(0, Math.min(320, availableAbove)),
            });
          }
        }, 200);
      } else {
        setShowToolPicker(false);
      }
    } else if (!showSlashPicker && !showDocPicker) {
      setShowToolPicker(false);
    }
  }, [workspaceId, cachedDocs, cachedTools, cachedCommands, showSlashPicker, showDocPicker]);

  const handleKeyDown = (e: React.KeyboardEvent): void => {
    if (e.key === 'Escape') {
      if (showSlashPicker) {
        e.preventDefault();
        setShowSlashPicker(false);
        return;
      }
      if (showDocPicker) {
        e.preventDefault();
        setShowDocPicker(false);
        return;
      }
      if (showToolPicker) {
        e.preventDefault();
        setShowToolPicker(false);
        return;
      }
    }

    if (e.key === 'Enter' && e.altKey) {
      e.preventDefault();
      handleInsert();
    } else if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      if (insertMode) handleInsert();
      else handleSend();
    }
  };

  // Clean up debounce timer on unmount
  useEffect(() => {
    return () => {
      if (debounceTimerRef.current !== null) {
        clearTimeout(debounceTimerRef.current);
      }
    };
  }, []);

  // Close pickers on click outside
  useEffect(() => {
    if (!showDocPicker && !showSlashPicker && !showToolPicker) return;

    const handleClickOutside = (): void => {
      setShowDocPicker(false);
      setShowSlashPicker(false);
      setShowToolPicker(false);
    };

    document.addEventListener('click', handleClickOutside);
    return () => document.removeEventListener('click', handleClickOutside);
  }, [showDocPicker, showSlashPicker, showToolPicker]);

  const placeholder = insertMode
    ? `Type a message... (Enter to insert as ${role}, ALT+Enter shortcut)`
    : 'Type a message... (/ for prompts, # for docs, @ for tools, Enter to send)';

  return (
    <div
      style={{ borderTop: '1px solid var(--pf-t--global--border--color--default)', position: 'relative' }}
      onDragOver={handleDragOver}
      onDragLeave={handleDragLeave}
      onDrop={handleDrop}
    >
      {isDragging && (
        <div style={{
          position: 'absolute',
          top: 0,
          left: 0,
          right: 0,
          bottom: 0,
          backgroundColor: 'rgba(0, 120, 215, 0.1)',
          border: '2px dashed var(--pf-t--global--text--color--brand--default)',
          zIndex: 10,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          fontSize: '1.2rem',
          color: 'var(--pf-t--global--text--color--brand--default)',
          pointerEvents: 'none',
        }}>
          Drop files here
        </div>
      )}

      <input
        ref={fileInputRef}
        type="file"
        multiple
        style={{ display: 'none' }}
        onChange={(e) => handleFileSelect(e.target.files)}
      />

      {attachments.length > 0 && (
        <AttachmentChips
          attachments={attachments}
          uploading={uploading}
          onRemove={handleRemoveAttachment}
          onToggleMode={handleToggleMode}
        />
      )}

      <Flex direction={{ default: 'column' }} style={{ padding: '1rem', gap: '0.5rem' }}>
        {insertMode && (
          <FlexItem>
            <ToggleGroup aria-label="Message role">
              <ToggleGroupItem
                text="User"
                isSelected={role === 'user'}
                onChange={() => setRole('user')}
              />
              <ToggleGroupItem
                text="Assistant"
                isSelected={role === 'assistant'}
                onChange={() => setRole('assistant')}
              />
              <ToggleGroupItem
                text="System"
                isSelected={role === 'system'}
                onChange={() => setRole('system')}
              />
            </ToggleGroup>
          </FlexItem>
        )}
        <Flex style={{ position: 'relative' }}>
          <FlexItem grow={{ default: 'grow' }}>
            <TextArea
              ref={textAreaRef}
              value={content}
              onChange={handleContentChange}
              onKeyDown={handleKeyDown}
              onPaste={handlePaste}
              placeholder={placeholder}
              aria-label="Chat message"
              rows={2}
              isDisabled={disabled}
              autoFocus
            />
          </FlexItem>
          <FlexItem alignSelf={{ default: 'alignSelfFlexEnd' }} style={{ display: 'flex', gap: '0.5rem', flexDirection: 'column' }}>
            <Button
              variant="plain"
              icon={<PaperclipIcon />}
              onClick={handleUploadClick}
              isDisabled={disabled || !conversationId}
              aria-label="Attach file"
            />
            <HelpPopover
              sectionId="file-attachments"
              description="Upload files to provide additional context for AI responses. Supports PDF, DOCX, images, and more."
            />
            <Switch
              id="insert-mode-toggle"
              label="Insert"
              isChecked={insertMode}
              onChange={(_e, checked) => setInsertMode(checked)}
            />
            <HelpPopover
              sectionId="conversations"
              description="Insert mode lets you add messages as Assistant or System without triggering AI. Use / for commands, # for docs, @ for tools, ALT+Enter to stage."
            />
            <Button
              variant="primary"
              icon={<PaperPlaneIcon />}
              onClick={insertMode ? handleInsert : handleSend}
              isDisabled={disabled || !content.trim()}
              aria-label={insertMode ? "Insert message" : "Send message"}
            />
          </FlexItem>
        </Flex>
      </Flex>

      {pendingTemplate && (
        <VariableForm
          template={pendingTemplate}
          onSubmit={handleVariableFormSubmit}
          onCancel={handleVariableFormCancel}
        />
      )}

      {showSlashPicker && (
        <SlashCommandPicker
          filterText={slashFilter}
          commands={cachedCommands}
          savedQueries={cachedSavedQueries}
          onSelect={handleSlashCommandSelect}
          onSelectSaved={(content) => {
            setContent(content);
            setShowSlashPicker(false);
            setSlashFilter('');
          }}
          position={slashPosition}
        />
      )}

      {showDocPicker && workspaceId && (
        <DocumentPicker
          filterText={docPickerFilter}
          documents={cachedDocs}
          onSelect={handleDocumentSelect}
          position={docPickerPosition}
        />
      )}

      {showToolPicker && workspaceId && (
        <ToolPicker
          filterText={toolFilter}
          tools={cachedTools}
          onSelect={handleToolSelect}
          position={toolPosition}
        />
      )}
    </div>
  );
}
