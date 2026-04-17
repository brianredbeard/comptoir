import { useEffect, useState } from 'react';
import { Button, PageSection } from '@patternfly/react-core';
import { Layout } from '../components/Layout';
import { promptsApi, PromptTemplate } from '../api/prompts';

export function PromptsPage() {
  const [prompts, setPrompts] = useState<PromptTemplate[]>([]);

  useEffect(() => {
    promptsApi.list().then(setPrompts).catch(console.error);
  }, []);

  return (
    <Layout>
      <PageSection>
        <h1 style={{ marginBottom: '1rem' }}>Prompt Templates</h1>
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr style={{ borderBottom: '2px solid #d2d2d2', textAlign: 'left' }}>
              <th style={{ padding: '0.5rem' }}>Name</th>
              <th style={{ padding: '0.5rem' }}>Version</th>
              <th style={{ padding: '0.5rem' }}>Tags</th>
              <th style={{ padding: '0.5rem' }}>Actions</th>
            </tr>
          </thead>
          <tbody>
            {prompts.map(p => (
              <tr key={p.id} style={{ borderBottom: '1px solid #d2d2d2' }}>
                <td style={{ padding: '0.5rem' }}>{p.name}</td>
                <td style={{ padding: '0.5rem' }}>v{p.version}</td>
                <td style={{ padding: '0.5rem' }}>{p.tags?.join(', ') || '—'}</td>
                <td style={{ padding: '0.5rem' }}>
                  <Button variant="link" size="sm" onClick={() => promptsApi.delete(p.id).then(() => setPrompts(prev => prev.filter(x => x.id !== p.id)))}>Delete</Button>
                </td>
              </tr>
            ))}
            {prompts.length === 0 && (
              <tr><td colSpan={4} style={{ padding: '2rem', textAlign: 'center', color: '#6a6e73' }}>No prompt templates</td></tr>
            )}
          </tbody>
        </table>
      </PageSection>
    </Layout>
  );
}
