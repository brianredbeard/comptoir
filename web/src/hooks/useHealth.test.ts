import { renderHook, waitFor } from '@testing-library/react';
import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { useHealth } from './useHealth';

describe('useHealth', () => {
  beforeEach(() => {
    global.fetch = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ status: { db: 'ok', spicedb: 'ok', providers: 'ok' } }),
    });
  });

  afterEach(() => {
    vi.clearAllMocks();
    vi.clearAllTimers();
  });

  it('fetches health status on mount', async () => {
    const { result } = renderHook(() => useHealth());

    await waitFor(() => {
      expect(result.current.db).toBe('ok');
    });

    expect(result.current.spicedb).toBe('ok');
    expect(result.current.providers).toBe('ok');
  });

  it('makes initial fetch call', () => {
    renderHook(() => useHealth());
    expect(global.fetch).toHaveBeenCalledWith('/readyz', expect.any(Object));
  });
});
