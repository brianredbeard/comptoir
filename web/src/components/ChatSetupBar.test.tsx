import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { ChatSetupBar } from './ChatSetupBar';

const mockPrompts = [
  { id: 'p1', name: 'Report Writer', content: 'You are a report writer', version: 1, is_enabled: true, variables: [], tags: [], workspace_id: undefined, created_at: '2026-01-01T00:00:00Z' },
  { id: 'p2', name: 'Code Helper', content: 'You are a code helper', version: 1, is_enabled: true, variables: [], tags: [], workspace_id: undefined, created_at: '2026-01-01T00:00:00Z' },
];

const mockWorkspaces = [
  { id: 'ws1', name: 'Engineering', description: '', cost_center: null, created_at: '2026-01-01T00:00:00Z' },
  { id: 'ws2', name: 'Marketing', description: '', cost_center: null, created_at: '2026-01-01T00:00:00Z' },
];

describe('ChatSetupBar', () => {
  describe('configure mode', () => {
    it('renders all interactive controls', () => {
      render(
        <ChatSetupBar
          mode="configure"
          selectedModel="default"
          onModelChange={vi.fn()}
          selectedPrompt=""
          onPromptChange={vi.fn()}
          prompts={mockPrompts}
          selectedWorkspace={null}
          onWorkspaceChange={vi.fn()}
          workspaces={mockWorkspaces}
        />
      );

      // ModelPicker is present (checking its internal text requires MSW setup)
      // Focus on prompt and workspace controls which are local to this component
      expect(screen.getByText('No prompt')).toBeInTheDocument();
      expect(screen.getByText('Personal')).toBeInTheDocument();
    });

    it('calls onPromptChange when prompt selected', async () => {
      const user = userEvent.setup();
      const onPromptChange = vi.fn();

      render(
        <ChatSetupBar
          mode="configure"
          selectedModel="default"
          onModelChange={vi.fn()}
          selectedPrompt=""
          onPromptChange={onPromptChange}
          prompts={mockPrompts}
          selectedWorkspace={null}
          onWorkspaceChange={vi.fn()}
          workspaces={mockWorkspaces}
        />
      );

      const promptToggle = screen.getByText('No prompt');
      await user.click(promptToggle);

      const option = screen.getByText('Report Writer');
      await user.click(option);

      expect(onPromptChange).toHaveBeenCalledWith('p1');
    });

    it('calls onWorkspaceChange when workspace selected', async () => {
      const user = userEvent.setup();
      const onWorkspaceChange = vi.fn();

      render(
        <ChatSetupBar
          mode="configure"
          selectedModel="default"
          onModelChange={vi.fn()}
          selectedPrompt=""
          onPromptChange={vi.fn()}
          prompts={mockPrompts}
          selectedWorkspace={null}
          onWorkspaceChange={onWorkspaceChange}
          workspaces={mockWorkspaces}
        />
      );

      const workspaceToggle = screen.getByText('Personal');
      await user.click(workspaceToggle);

      const option = screen.getByText('Engineering');
      await user.click(option);

      expect(onWorkspaceChange).toHaveBeenCalledWith('ws1');
    });

    it('renders help trigger', () => {
      render(
        <ChatSetupBar
          mode="configure"
          selectedModel="default"
          onModelChange={vi.fn()}
          selectedPrompt=""
          onPromptChange={vi.fn()}
          prompts={mockPrompts}
          selectedWorkspace={null}
          onWorkspaceChange={vi.fn()}
          workspaces={mockWorkspaces}
        />
      );

      expect(screen.getByText('How setup works')).toBeInTheDocument();
    });
  });

  describe('context mode', () => {
    it('shows prompt and workspace as display-only labels', () => {
      render(
        <ChatSetupBar
          mode="context"
          selectedModel="default"
          onModelChange={vi.fn()}
          selectedPrompt="p1"
          prompts={mockPrompts}
          activePromptLabel="Report Writer"
          selectedWorkspace="ws1"
          workspaces={mockWorkspaces}
          activeWorkspaceName="Engineering"
        />
      );

      expect(screen.getByText('Report Writer')).toBeInTheDocument();
      expect(screen.getByText('Engineering')).toBeInTheDocument();
      // ModelPicker is present and interactive (context mode allows model changes)
    });

    it('does not render prompt dropdown in context mode', () => {
      render(
        <ChatSetupBar
          mode="context"
          selectedModel="default"
          onModelChange={vi.fn()}
          selectedPrompt="p1"
          prompts={mockPrompts}
          activePromptLabel="Report Writer"
          selectedWorkspace="ws1"
          workspaces={mockWorkspaces}
          activeWorkspaceName="Engineering"
        />
      );

      // Should not have an expandable toggle for prompt in context mode
      const reportLabel = screen.getByText('Report Writer');
      expect(reportLabel.tagName).not.toBe('BUTTON');
    });
  });
});
