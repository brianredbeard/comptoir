import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { SlashCommandPicker } from './SlashCommandPicker';
import { PromptTemplate } from '../api/prompts';

const mockCommands: PromptTemplate[] = [
  {
    id: '1',
    name: 'Code Review',
    command: 'review',
    content: 'Review code',
    version: 1,
    variables: [],
    is_enabled: true,
    tags: [],
    created_at: '2026-04-18T00:00:00Z',
  },
  {
    id: '2',
    name: 'Bug Report',
    command: 'bug',
    content: 'File bug',
    version: 1,
    variables: [],
    is_enabled: true,
    tags: [],
    created_at: '2026-04-18T00:00:00Z',
  },
];

describe('SlashCommandPicker', () => {
  it('shows loading state', () => {
    renderWithAuth(
      <SlashCommandPicker
        filterText=""
        commands={null}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('Loading commands...')).toBeInTheDocument();
  });

  it('shows empty state', () => {
    renderWithAuth(
      <SlashCommandPicker
        filterText=""
        commands={[]}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('No slash commands available')).toBeInTheDocument();
  });

  it('renders commands list', () => {
    renderWithAuth(
      <SlashCommandPicker
        filterText=""
        commands={mockCommands}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('/review')).toBeInTheDocument();
    expect(screen.getByText('Code Review')).toBeInTheDocument();
    expect(screen.getByText('/bug')).toBeInTheDocument();
    expect(screen.getByText('Bug Report')).toBeInTheDocument();
    const versionBadges = screen.getAllByText('v1');
    expect(versionBadges).toHaveLength(2);
  });

  it('filters by command text', () => {
    renderWithAuth(
      <SlashCommandPicker
        filterText="rev"
        commands={mockCommands}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('/review')).toBeInTheDocument();
    expect(screen.queryByText('/bug')).not.toBeInTheDocument();
  });

  it('filters by name', () => {
    renderWithAuth(
      <SlashCommandPicker
        filterText="bug"
        commands={mockCommands}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('Bug Report')).toBeInTheDocument();
    expect(screen.queryByText('Code Review')).not.toBeInTheDocument();
  });

  it('limits results to 10 items', () => {
    const manyCommands = Array.from({ length: 15 }, (_, i) => ({
      ...mockCommands[0],
      id: `cmd-${i}`,
      name: `Command ${i}`,
      command: `cmd${i}`,
    }));

    renderWithAuth(
      <SlashCommandPicker
        filterText=""
        commands={manyCommands}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    const menuItems = screen.getAllByRole('menuitem');
    expect(menuItems).toHaveLength(10);
  });

  it('calls onSelect when command clicked', () => {
    const onSelect = vi.fn();

    renderWithAuth(
      <SlashCommandPicker
        filterText=""
        commands={mockCommands}
        onSelect={onSelect}
        position={{ top: 100, left: 50 }}
      />
    );

    screen.getByRole('menuitem', { name: /review/ }).click();

    expect(onSelect).toHaveBeenCalledWith(mockCommands[0]);
  });
});
