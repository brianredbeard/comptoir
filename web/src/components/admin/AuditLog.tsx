import { useEffect, useState } from 'react';
import { adminApi, AuditEvent } from '../../api/admin';

export function AuditLog() {
  const [events, setEvents] = useState<AuditEvent[]>([]);

  useEffect(() => { adminApi.queryAudit().then(setEvents).catch(console.error); }, []);

  return (
    <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '0.85rem' }}>
      <thead>
        <tr style={{ borderBottom: '2px solid var(--pf-t--global--border--color--default)', textAlign: 'left' }}>
          <th style={{ padding: '0.5rem' }}>Time</th>
          <th style={{ padding: '0.5rem' }}>Actor</th>
          <th style={{ padding: '0.5rem' }}>Action</th>
          <th style={{ padding: '0.5rem' }}>Resource</th>
        </tr>
      </thead>
      <tbody>
        {events.map((e, i) => (
          <tr key={i} style={{ borderBottom: '1px solid var(--pf-t--global--border--color--default)' }}>
            <td style={{ padding: '0.5rem', fontFamily: 'monospace' }}>{new Date(e.timestamp).toLocaleString()}</td>
            <td style={{ padding: '0.5rem' }}>{e.actor_id}</td>
            <td style={{ padding: '0.5rem', fontFamily: 'monospace' }}>{e.action}</td>
            <td style={{ padding: '0.5rem' }}>{e.resource_type}:{e.resource_id}</td>
          </tr>
        ))}
        {events.length === 0 && (
          <tr><td colSpan={4} style={{ padding: '2rem', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>No audit events</td></tr>
        )}
      </tbody>
    </table>
  );
}
