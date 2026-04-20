import { describe, it, expect } from 'vitest';
import { attachmentsApi } from './attachments';

describe('Attachments API', () => {
  describe('upload', () => {
    it('uploads file and returns attachment', async () => {
      const file = new File(['content'], 'test.txt', { type: 'text/plain' });
      const attachment = await attachmentsApi.upload('conv-1', file);

      expect(attachment.id).toBe('att-1');
      expect(attachment.filename).toBe('file.txt');
      expect(attachment.mime_type).toBe('text/plain');
    });
  });

  describe('delete', () => {
    it('deletes attachment', async () => {
      await expect(attachmentsApi.delete('conv-1', 'att-1')).resolves.toBeUndefined();
    });
  });

  describe('updateMode', () => {
    it('updates attachment mode', async () => {
      await expect(attachmentsApi.updateMode('conv-1', 'att-1', 'rag')).resolves.toBeUndefined();
    });
  });
});
