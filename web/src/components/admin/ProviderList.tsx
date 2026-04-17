import { useEffect, useState } from 'react';
import { Button, Label } from '@patternfly/react-core';
import { adminApi, Provider } from '../../api/admin';

export function ProviderList() {
  const [providers, setProviders] = useState<Provider[]>([]);

  useEffect(() => { adminApi.listProviders().then(setProviders).catch(console.error); }, []);

  return (
    <div>
      <table style={{ width: '100%', borderCollapse: 'collapse' }}>
        <thead>
          <tr style={{ borderBottom: '2px solid #d2d2d2', textAlign: 'left' }}>
            <th style={{ padding: '0.5rem' }}>Name</th>
            <th style={{ padding: '0.5rem' }}>Type</th>
            <th style={{ padding: '0.5rem' }}>Endpoint</th>
            <th style={{ padding: '0.5rem' }}>Status</th>
            <th style={{ padding: '0.5rem' }}>Actions</th>
          </tr>
        </thead>
        <tbody>
          {providers.map(p => (
            <tr key={p.id} style={{ borderBottom: '1px solid #d2d2d2' }}>
              <td style={{ padding: '0.5rem' }}>{p.name}</td>
              <td style={{ padding: '0.5rem' }}>{p.type}</td>
              <td style={{ padding: '0.5rem', fontFamily: 'monospace', fontSize: '0.85rem' }}>{p.endpoint_url || '—'}</td>
              <td style={{ padding: '0.5rem' }}>
                <Label color={p.is_enabled ? 'green' : 'grey'}>{p.is_enabled ? 'Enabled' : 'Disabled'}</Label>
              </td>
              <td style={{ padding: '0.5rem' }}>
                <Button variant="link" size="sm" onClick={() => adminApi.deleteProvider(p.id).then(() => setProviders(prev => prev.filter(x => x.id !== p.id)))}>
                  Delete
                </Button>
              </td>
            </tr>
          ))}
          {providers.length === 0 && (
            <tr><td colSpan={5} style={{ padding: '2rem', textAlign: 'center', color: '#6a6e73' }}>No providers configured</td></tr>
          )}
        </tbody>
      </table>
    </div>
  );
}
