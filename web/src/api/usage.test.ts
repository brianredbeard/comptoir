import { describe, it, expect, beforeEach, vi } from 'vitest';
import { usage } from './usage';

describe('usage API', () => {
  beforeEach(() => {
    global.fetch = vi.fn();
  });

  it('queryByUser includes date params', async () => {
    (global.fetch as any).mockResolvedValueOnce({
      ok: true,
      json: async () => ({ data: [] }),
    });

    await usage.queryByUser('2026-04-01', '2026-04-30');

    expect(global.fetch).toHaveBeenCalledWith(
      expect.stringContaining('date_start=2026-04-01'),
      expect.any(Object)
    );
    expect(global.fetch).toHaveBeenCalledWith(
      expect.stringContaining('date_end=2026-04-30'),
      expect.any(Object)
    );
  });

  it('exportCSV returns blob URL', async () => {
    const mockBlob = new Blob(['csv data'], { type: 'text/csv' });
    (global.fetch as any).mockResolvedValueOnce({
      ok: true,
      blob: async () => mockBlob,
    });

    const url = await usage.exportCSV('2026-04-01', '2026-04-30');

    expect(url).toContain('blob:');
  });
});
