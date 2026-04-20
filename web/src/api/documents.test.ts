import { describe, it, expect } from 'vitest';
import { documentsApi } from './documents';

describe('Documents API', () => {
  describe('list', () => {
    it('returns documents for workspace', async () => {
      const docs = await documentsApi.list('ws-1');

      expect(docs).toHaveLength(1);
      expect(docs[0].filename).toBe('test.pdf');
      expect(docs[0].status).toBe('ready');
    });
  });

  describe('upload', () => {
    it('uploads document', async () => {
      const file = new File(['content'], 'doc.pdf', { type: 'application/pdf' });
      const doc = await documentsApi.upload('ws-1', file);

      expect(doc.id).toBe('new-doc-id');
      expect(doc.status).toBe('processing');
    });
  });

  describe('delete', () => {
    it('deletes document', async () => {
      const response = await documentsApi.delete('doc-1');
      expect(response.status).toBe(204);
    });
  });
});
