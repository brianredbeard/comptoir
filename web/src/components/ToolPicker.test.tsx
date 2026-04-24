import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { ToolPicker } from './ToolPicker';
import { AvailableTool } from '../api/mcp';

const mockTools: AvailableTool[] = [
  {
    name: 'search_documents',
    description: 'Search through documents',
    server_name: 'forgejo',
  },
  {
    name: 'analyze_code',
    description: 'Analyze code quality',
    server_name: 'forgejo',
  },
];

describe('ToolPicker', () => {
  it('shows loading state', () => {
    renderWithAuth(
      <ToolPicker
        filterText=""
        tools={null}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('Loading tools...')).toBeInTheDocument();
  });

  it('shows empty state when no tools', () => {
    renderWithAuth(
      <ToolPicker
        filterText=""
        tools={[]}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('No tools available')).toBeInTheDocument();
  });

  it('renders tool list', () => {
    renderWithAuth(
      <ToolPicker
        filterText=""
        tools={mockTools}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('search_documents')).toBeInTheDocument();
    expect(screen.getByText('Search through documents')).toBeInTheDocument();
    expect(screen.getByText('analyze_code')).toBeInTheDocument();
  });

  it('filters by name', () => {
    renderWithAuth(
      <ToolPicker
        filterText="search"
        tools={mockTools}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('search_documents')).toBeInTheDocument();
    expect(screen.queryByText('analyze_code')).not.toBeInTheDocument();
  });

  it('filters by description', () => {
    renderWithAuth(
      <ToolPicker
        filterText="quality"
        tools={mockTools}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('analyze_code')).toBeInTheDocument();
    expect(screen.queryByText('search_documents')).not.toBeInTheDocument();
  });

  it('shows no matches message when filtered empty', () => {
    renderWithAuth(
      <ToolPicker
        filterText="nonexistent"
        tools={mockTools}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('No matching tools')).toBeInTheDocument();
  });

  it('calls onSelect when tool clicked', () => {
    const onSelect = vi.fn();

    renderWithAuth(
      <ToolPicker
        filterText=""
        tools={mockTools}
        onSelect={onSelect}
        position={{ top: 100, left: 50 }}
      />
    );

    screen.getByText('search_documents').click();

    expect(onSelect).toHaveBeenCalledWith(mockTools[0]);
  });
});
