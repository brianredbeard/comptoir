import { describe, it, expect } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { useConversations } from './useConversations';

describe('useConversations', () => {
  it('loads conversations on mount', async () => {
    const { result } = renderHook(() => useConversations());

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    expect(result.current.conversations).toHaveLength(1);
    expect(result.current.conversations[0].title).toBe('Test Chat');
  });

  it('creates new conversation', async () => {
    const { result } = renderHook(() => useConversations());

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    const newConv = await result.current.create('New Chat', 'gpt-4', 'System prompt');

    expect(newConv.id).toBe('new-conv-id');
    expect(newConv.title).toBe('New Chat');
  });

  it('removes conversation', async () => {
    const { result } = renderHook(() => useConversations());

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    await result.current.remove('conv-1');

    // Refresh should be called, re-fetching the list
    await waitFor(() => {
      expect(result.current.conversations).toHaveLength(1);
    });
  });

  it('refreshes conversation list', async () => {
    const { result } = renderHook(() => useConversations());

    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });

    await result.current.refresh();

    expect(result.current.conversations).toHaveLength(1);
  });
});
