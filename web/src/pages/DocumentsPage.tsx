import { useEffect, useRef, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  CardBody,
  CardTitle,
  Label,
  MenuToggle,
  PageSection,
  Select,
  SelectList,
  SelectOption,
  Title,
} from '@patternfly/react-core';
import { Layout } from '../components/Layout';
import { documentsApi, Document } from '../api/documents';
import { workspacesApi, Workspace } from '../api/workspaces';
import { HelpPopover } from '../components/help/HelpPopover';
import { useHealth } from '../hooks/useHealth';

const STATUS_COLORS: Record<string, 'blue' | 'green' | 'red' | 'grey'> = {
  queued: 'blue',
  processing: 'blue',
  ready: 'green',
  failed: 'red',
  unavailable: 'grey',
  pending: 'blue',
  error: 'red',
};

const STATUS_DESCRIPTIONS: { label: string; description: string; color: 'blue' | 'green' | 'red' | 'grey' }[] = [
  { label: 'Queued', description: 'Document uploaded, waiting to be processed', color: 'blue' },
  { label: 'Processing', description: 'Document is being indexed for search', color: 'blue' },
  { label: 'Ready', description: 'Document is available for chat context', color: 'green' },
  { label: 'Failed', description: 'Processing encountered an error', color: 'red' },
  { label: 'Unavailable', description: 'Indexing service is not configured', color: 'grey' },
];

export function DocumentsPage(): React.JSX.Element {
  const [documents, setDocuments] = useState<Document[]>([]);
  const [workspaceId, setWorkspaceId] = useState<string | null>(null);
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [wsPickerOpen, setWsPickerOpen] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);
  const health = useHealth();
  const ragAvailable = health.rag === 'ok';

  useEffect(() => {
    workspacesApi.list().then(setWorkspaces).catch(console.error);
  }, []);

  useEffect(() => {
    if (workspaceId) {
      documentsApi.list(workspaceId).then(setDocuments).catch(console.error);
    } else {
      setDocuments([]);
    }
  }, [workspaceId]);

  const handleUpload = async (): Promise<void> => {
    const file = fileRef.current?.files?.[0];
    if (!file || !workspaceId) return;
    await documentsApi.upload(workspaceId, file);
    documentsApi.list(workspaceId).then(setDocuments);
    if (fileRef.current) fileRef.current.value = '';
  };

  const selectedWorkspace = workspaces.find(w => w.id === workspaceId);

  return (
    <Layout>
      <PageSection>
        <div style={{ marginBottom: '1.5rem' }}>
          <Title headingLevel="h1" style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
            Documents
            <HelpPopover
              sectionId="documents-rag"
              description="Upload documents to add knowledge to this workspace. Documents are automatically used as context when chatting in this workspace."
            />
          </Title>
          <p style={{ color: 'var(--pf-t--global--text--color--subtle)', marginTop: '0.5rem' }}>
            Documents add knowledge to your workspace. Uploaded documents are automatically used as context when chatting.
          </p>
        </div>

        {/* Section 1: Choose Workspace */}
        <Card style={{ marginBottom: '1rem' }}>
          <CardTitle>Choose Workspace</CardTitle>
          <CardBody>
            <p style={{ color: 'var(--pf-t--global--text--color--subtle)', marginBottom: '0.75rem', fontSize: '0.875rem' }}>
              Select a workspace to manage its documents. Each workspace has its own document collection.
            </p>
            <Select
              aria-label="Workspace selector"
              isOpen={wsPickerOpen}
              selected={workspaceId || ''}
              onSelect={(_e, val) => { setWorkspaceId(val as string || null); setWsPickerOpen(false); }}
              onOpenChange={setWsPickerOpen}
              toggle={(ref) => (
                <MenuToggle ref={ref} onClick={() => setWsPickerOpen(!wsPickerOpen)} isExpanded={wsPickerOpen} style={{ minWidth: '250px' }}>
                  {selectedWorkspace?.name || 'Select a workspace to get started'}
                </MenuToggle>
              )}
            >
              <SelectList>
                {workspaces.map(ws => (
                  <SelectOption key={ws.id} value={ws.id}>{ws.name}</SelectOption>
                ))}
                {workspaces.length === 0 && (
                  <SelectOption value="" isDisabled>No workspaces available</SelectOption>
                )}
              </SelectList>
            </Select>
          </CardBody>
        </Card>

        {/* Section 2: Upload Documents */}
        <Card style={{ marginBottom: '1rem', opacity: workspaceId ? 1 : 0.5 }}>
          <CardTitle>Upload Documents</CardTitle>
          <CardBody>
            {health.rag === 'unknown' && (
              <Alert variant="info" isInline title="Checking document indexing service..." style={{ marginBottom: '1rem' }}>
                Upload will be enabled once the system health check completes.
              </Alert>
            )}
            {health.rag === 'unavailable' && (
              <Alert variant="warning" isInline title="Document indexing is not available" style={{ marginBottom: '1rem' }}>
                Uploads will not be processed. The knowledge service is not configured.
              </Alert>
            )}
            {health.rag === 'error' && (
              <Alert variant="danger" isInline title="Document indexing service error" style={{ marginBottom: '1rem' }}>
                New uploads may not be processed. The knowledge service is experiencing issues.
              </Alert>
            )}
            <p style={{ color: 'var(--pf-t--global--text--color--subtle)', marginBottom: '0.75rem', fontSize: '0.875rem' }}>
              Accepted formats: .pdf, .docx, .html, .epub, .txt, .md
            </p>
            <div style={{ display: 'flex', gap: '0.5rem', alignItems: 'center' }}>
              <input type="file" ref={fileRef} accept=".pdf,.docx,.html,.epub,.txt,.md" disabled={!workspaceId} />
              <Button variant="primary" onClick={handleUpload} isDisabled={!workspaceId || !ragAvailable}>Upload</Button>
            </div>
          </CardBody>
        </Card>

        {/* Section 3: Document Readiness */}
        <Card style={{ marginBottom: '1rem' }}>
          <CardTitle>Document Readiness</CardTitle>
          <CardBody>
            {/* Status legend */}
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: '1rem', marginBottom: '1rem', padding: '0.75rem', background: 'var(--pf-t--global--background--color--secondary--default)', borderRadius: '6px' }}>
              {STATUS_DESCRIPTIONS.map(s => (
                <div key={s.label} style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', fontSize: '0.875rem' }}>
                  <Label color={s.color}>{s.label}</Label>
                  <span style={{ color: 'var(--pf-t--global--text--color--subtle)' }}>{s.label}: {s.description}</span>
                </div>
              ))}
            </div>

            <table style={{ width: '100%', borderCollapse: 'collapse' }}>
              <thead>
                <tr style={{ borderBottom: '2px solid var(--pf-t--global--border--color--default)', textAlign: 'left' }}>
                  <th style={{ padding: '0.75rem' }}>Filename</th>
                  <th style={{ padding: '0.75rem' }}>Type</th>
                  <th style={{ padding: '0.75rem' }}>Status</th>
                  <th style={{ padding: '0.75rem' }}>Chunks</th>
                  <th style={{ padding: '0.75rem' }}>Actions</th>
                </tr>
              </thead>
              <tbody>
                {documents.map(d => (
                  <tr key={d.id} style={{ borderBottom: '1px solid var(--pf-t--global--border--color--default)' }}>
                    <td style={{ padding: '0.75rem' }}>{d.filename}</td>
                    <td style={{ padding: '0.75rem', fontFamily: 'monospace', fontSize: '0.85rem' }}>{d.mime_type}</td>
                    <td style={{ padding: '0.75rem' }}>
                      <Label color={STATUS_COLORS[d.status] ?? 'grey'}>{d.status}</Label>
                    </td>
                    <td style={{ padding: '0.75rem' }}>{d.chunk_count}</td>
                    <td style={{ padding: '0.75rem' }}>
                      <Button variant="link" size="sm" isDanger onClick={() => documentsApi.delete(d.id).then(() => setDocuments(prev => prev.filter(x => x.id !== d.id)))}>Delete</Button>
                    </td>
                  </tr>
                ))}
                {documents.length === 0 && (
                  <tr><td colSpan={5} style={{ padding: '2rem', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>{workspaceId ? 'No documents in this workspace' : 'Select a workspace to see documents'}</td></tr>
                )}
              </tbody>
            </table>
          </CardBody>
        </Card>

        {/* Section 4: How to Use Ready Documents */}
        <Card>
          <CardTitle>How to Use Ready Documents</CardTitle>
          <CardBody>
            <ul style={{ margin: 0, paddingLeft: '1.25rem', color: 'var(--pf-t--global--text--color--subtle)', fontSize: '0.875rem' }}>
              <li style={{ marginBottom: '0.5rem' }}>Ready documents are automatically available as context in workspace chats.</li>
              <li>Type <code>#</code> in the chat input to focus on specific documents.</li>
            </ul>
          </CardBody>
        </Card>
      </PageSection>
    </Layout>
  );
}
