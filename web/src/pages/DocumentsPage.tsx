import { useEffect, useRef, useState } from 'react';
import { Button, Label, PageSection } from '@patternfly/react-core';
import { Layout } from '../components/Layout';
import { WorkspaceSwitcher } from '../components/WorkspaceSwitcher';
import { documentsApi, Document } from '../api/documents';
import { HelpTooltip } from '../components/help/HelpTooltip';

export function DocumentsPage() {
  const [documents, setDocuments] = useState<Document[]>([]);
  const [workspaceId, setWorkspaceId] = useState<string | null>(null);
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
    if (fileRef.current) fileRef.current.value = '';
  };

  return (
    <Layout>
      <PageSection>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '1.5rem' }}>
          <h1 style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
            Documents
            <HelpTooltip
              sectionId="documents-rag"
              description="Upload documents for AI knowledge retrieval (RAG). Attach them to messages using # in chat."
            />
          </h1>
          <WorkspaceSwitcher value={workspaceId} onChange={setWorkspaceId} />
        </div>

        {!workspaceId ? (
          <div style={{ textAlign: 'center', padding: '3rem', color: '#6a6e73' }}>
            Select a workspace to manage documents.
          </div>
        ) : (
          <>
            <div style={{ display: 'flex', gap: '0.5rem', alignItems: 'center', marginBottom: '1rem', padding: '1rem', background: 'white', borderRadius: '8px' }}>
              <input type="file" ref={fileRef} accept=".pdf,.docx,.html,.epub,.txt,.md" />
              <Button variant="primary" onClick={handleUpload}>Upload</Button>
            </div>

            <table style={{ width: '100%', borderCollapse: 'collapse', background: 'white', borderRadius: '8px' }}>
              <thead>
                <tr style={{ borderBottom: '2px solid #d2d2d2', textAlign: 'left' }}>
                  <th style={{ padding: '0.75rem' }}>Filename</th>
                  <th style={{ padding: '0.75rem' }}>Type</th>
                  <th style={{ padding: '0.75rem' }}>Status</th>
                  <th style={{ padding: '0.75rem' }}>Chunks</th>
                  <th style={{ padding: '0.75rem' }}>Actions</th>
                </tr>
              </thead>
              <tbody>
                {documents.map(d => (
                  <tr key={d.id} style={{ borderBottom: '1px solid #d2d2d2' }}>
                    <td style={{ padding: '0.75rem' }}>{d.filename}</td>
                    <td style={{ padding: '0.75rem', fontFamily: 'monospace', fontSize: '0.85rem' }}>{d.mime_type}</td>
                    <td style={{ padding: '0.75rem' }}>
                      <Label color={d.status === 'ready' ? 'green' : d.status === 'error' ? 'red' : 'blue'}>{d.status}</Label>
                    </td>
                    <td style={{ padding: '0.75rem' }}>{d.chunk_count}</td>
                    <td style={{ padding: '0.75rem' }}>
                      <Button variant="link" size="sm" isDanger onClick={() => documentsApi.delete(d.id).then(() => setDocuments(prev => prev.filter(x => x.id !== d.id)))}>Delete</Button>
                    </td>
                  </tr>
                ))}
                {documents.length === 0 && (
                  <tr><td colSpan={5} style={{ padding: '2rem', textAlign: 'center', color: '#6a6e73' }}>No documents in this workspace</td></tr>
                )}
              </tbody>
            </table>
          </>
        )}
      </PageSection>
    </Layout>
  );
}
