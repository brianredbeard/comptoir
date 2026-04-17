import { useEffect, useRef, useState } from 'react';
import { Button, Label, PageSection } from '@patternfly/react-core';
import { Layout } from '../components/Layout';
import { documentsApi, Document } from '../api/documents';

export function DocumentsPage() {
  const [documents, setDocuments] = useState<Document[]>([]);
  const [workspaceId] = useState(''); // TODO: use workspace context
  const fileRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (workspaceId) {
      documentsApi.list(workspaceId).then(setDocuments).catch(console.error);
    }
  }, [workspaceId]);

  const handleUpload = async () => {
    const file = fileRef.current?.files?.[0];
    if (!file || !workspaceId) return;
    await documentsApi.upload(workspaceId, file);
    documentsApi.list(workspaceId).then(setDocuments);
  };

  return (
    <Layout>
      <PageSection>
        <h1 style={{ marginBottom: '1rem' }}>Documents</h1>
        <div style={{ marginBottom: '1rem' }}>
          <input type="file" ref={fileRef} accept=".pdf,.docx,.html,.epub,.txt,.md" />
          <Button variant="primary" onClick={handleUpload} style={{ marginLeft: '0.5rem' }}>Upload</Button>
        </div>
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr style={{ borderBottom: '2px solid #d2d2d2', textAlign: 'left' }}>
              <th style={{ padding: '0.5rem' }}>Filename</th>
              <th style={{ padding: '0.5rem' }}>Type</th>
              <th style={{ padding: '0.5rem' }}>Status</th>
              <th style={{ padding: '0.5rem' }}>Chunks</th>
              <th style={{ padding: '0.5rem' }}>Actions</th>
            </tr>
          </thead>
          <tbody>
            {documents.map(d => (
              <tr key={d.id} style={{ borderBottom: '1px solid #d2d2d2' }}>
                <td style={{ padding: '0.5rem' }}>{d.filename}</td>
                <td style={{ padding: '0.5rem' }}>{d.mime_type}</td>
                <td style={{ padding: '0.5rem' }}>
                  <Label color={d.status === 'ready' ? 'green' : d.status === 'error' ? 'red' : 'blue'}>{d.status}</Label>
                </td>
                <td style={{ padding: '0.5rem' }}>{d.chunk_count}</td>
                <td style={{ padding: '0.5rem' }}>
                  <Button variant="link" size="sm" onClick={() => documentsApi.delete(d.id).then(() => setDocuments(prev => prev.filter(x => x.id !== d.id)))}>Delete</Button>
                </td>
              </tr>
            ))}
            {documents.length === 0 && (
              <tr><td colSpan={5} style={{ padding: '2rem', textAlign: 'center', color: '#6a6e73' }}>No documents uploaded</td></tr>
            )}
          </tbody>
        </table>
      </PageSection>
    </Layout>
  );
}
