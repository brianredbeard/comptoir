import { useState } from 'react';
import { Flex, FlexItem, Label, MenuToggle, Select, SelectList, SelectOption } from '@patternfly/react-core';
import { ModelPicker } from './ModelPicker';
import { HelpPopoverTrigger } from './help/HelpPopoverTrigger';
import { PromptTemplate } from '../api/prompts';
import { Workspace } from '../api/workspaces';

interface ChatSetupBarProps {
  mode: 'configure' | 'context';
  selectedModel: string;
  onModelChange: (modelId: string) => void;
  selectedPrompt: string;
  onPromptChange?: (promptId: string) => void;
  prompts: PromptTemplate[];
  activePromptLabel?: string;
  selectedWorkspace: string | null;
  onWorkspaceChange?: (workspaceId: string) => void;
  workspaces: Workspace[];
  activeWorkspaceName?: string;
}

export function ChatSetupBar({
  mode,
  selectedModel,
  onModelChange,
  selectedPrompt,
  onPromptChange,
  prompts,
  activePromptLabel,
  selectedWorkspace,
  onWorkspaceChange,
  workspaces,
  activeWorkspaceName,
}: ChatSetupBarProps): React.JSX.Element {
  const [promptPickerOpen, setPromptPickerOpen] = useState(false);
  const [workspacePickerOpen, setWorkspacePickerOpen] = useState(false);

  const selectedPromptTemplate = prompts.find(p => p.id === selectedPrompt);
  const selectedWorkspaceObj = workspaces.find(w => w.id === selectedWorkspace);

  return (
    <div style={{ borderBottom: '1px solid var(--pf-t--global--border--color--default)', padding: '0.75rem 1rem', background: 'var(--pf-t--global--background--color--secondary--default)' }}>
      <Flex gap={{ default: 'gapMd' }} alignItems={{ default: 'alignItemsCenter' }}>
        <FlexItem>
          <ModelPicker value={selectedModel} onChange={onModelChange} />
        </FlexItem>

        {mode === 'configure' ? (
          <FlexItem>
            <Select
              aria-label="Prompt template"
              isOpen={promptPickerOpen}
              selected={selectedPrompt}
              onSelect={(_e, val) => {
                onPromptChange?.(val as string);
                setPromptPickerOpen(false);
              }}
              onOpenChange={setPromptPickerOpen}
              toggle={(ref) => (
                <MenuToggle
                  ref={ref}
                  onClick={() => setPromptPickerOpen(!promptPickerOpen)}
                  isExpanded={promptPickerOpen}
                  style={{ minWidth: '180px' }}
                >
                  {selectedPromptTemplate?.name || 'No prompt'}
                </MenuToggle>
              )}
            >
              <SelectList>
                <SelectOption value="">No prompt</SelectOption>
                {prompts.filter(p => p.is_enabled).map(p => (
                  <SelectOption key={p.id} value={p.id}>
                    {p.name}
                  </SelectOption>
                ))}
              </SelectList>
            </Select>
          </FlexItem>
        ) : (
          <FlexItem>
            <Label color="blue" aria-label="Current prompt">{activePromptLabel || 'No system prompt'}</Label>
          </FlexItem>
        )}

        {mode === 'configure' ? (
          <FlexItem>
            <Select
              aria-label="Workspace"
              isOpen={workspacePickerOpen}
              selected={selectedWorkspace || ''}
              onSelect={(_e, val) => {
                onWorkspaceChange?.(val as string);
                setWorkspacePickerOpen(false);
              }}
              onOpenChange={setWorkspacePickerOpen}
              toggle={(ref) => (
                <MenuToggle
                  ref={ref}
                  onClick={() => setWorkspacePickerOpen(!workspacePickerOpen)}
                  isExpanded={workspacePickerOpen}
                  style={{ minWidth: '180px' }}
                >
                  {selectedWorkspaceObj?.name || 'Personal'}
                </MenuToggle>
              )}
            >
              <SelectList>
                <SelectOption value="">Personal</SelectOption>
                {workspaces.map(w => (
                  <SelectOption key={w.id} value={w.id}>
                    {w.name}
                  </SelectOption>
                ))}
              </SelectList>
            </Select>
          </FlexItem>
        ) : (
          <FlexItem>
            <Label color="grey" aria-label="Current workspace">{activeWorkspaceName || 'Personal'}</Label>
          </FlexItem>
        )}

        <FlexItem>
          <HelpPopoverTrigger
            sectionId="chat-setup"
            description="Model, prompt, and workspace settings for your conversation. In configure mode (no active chat), all controls set up your next conversation. In context mode (active chat), the model can be changed for future messages, while prompt and workspace show the current conversation's settings."
            label="How setup works"
          />
        </FlexItem>
      </Flex>
    </div>
  );
}
