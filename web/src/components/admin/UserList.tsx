import { useEffect, useState } from 'react';
import { Label } from '@patternfly/react-core';
import { adminApi, AdminUser } from '../../api/admin';

export function UserList() {
  const [users, setUsers] = useState<AdminUser[]>([]);

  useEffect(() => { adminApi.listUsers().then(setUsers).catch(console.error); }, []);

  return (
    <table style={{ width: '100%', borderCollapse: 'collapse' }}>
      <thead>
        <tr style={{ borderBottom: '2px solid #d2d2d2', textAlign: 'left' }}>
          <th style={{ padding: '0.5rem' }}>Email</th>
          <th style={{ padding: '0.5rem' }}>Name</th>
          <th style={{ padding: '0.5rem' }}>Status</th>
          <th style={{ padding: '0.5rem' }}>Last Login</th>
        </tr>
      </thead>
      <tbody>
        {users.map(u => (
          <tr key={u.id} style={{ borderBottom: '1px solid #d2d2d2' }}>
            <td style={{ padding: '0.5rem' }}>{u.email}</td>
            <td style={{ padding: '0.5rem' }}>{u.display_name}</td>
            <td style={{ padding: '0.5rem' }}>
              <Label color={u.status === 'active' ? 'green' : 'red'}>{u.status}</Label>
            </td>
            <td style={{ padding: '0.5rem' }}>{u.last_login_at ? new Date(u.last_login_at).toLocaleString() : '—'}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
