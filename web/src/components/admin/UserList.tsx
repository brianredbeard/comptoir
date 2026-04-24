import { useEffect, useState } from 'react';
import { Button, Label } from '@patternfly/react-core';
import { adminApi, AdminUser } from '../../api/admin';

export function UserList() {
  const [users, setUsers] = useState<AdminUser[]>([]);

  const load = () => adminApi.listUsers().then(setUsers).catch(console.error);
  useEffect(() => { load(); }, []);

  const suspend = (id: string) => adminApi.updateUserStatus(id, 'suspend').then(load);
  const activate = (id: string) => adminApi.updateUserStatus(id, 'activate').then(load);
  const deleteUser = (id: string) => {
    if (confirm('Delete this user? This cannot be undone.')) {
      adminApi.deleteUser(id).then(load);
    }
  };

  return (
    <table style={{ width: '100%', borderCollapse: 'collapse' }}>
      <thead>
        <tr style={{ borderBottom: '2px solid var(--pf-t--global--border--color--default)', textAlign: 'left' }}>
          <th style={{ padding: '0.75rem' }}>Email</th>
          <th style={{ padding: '0.75rem' }}>Name</th>
          <th style={{ padding: '0.75rem' }}>Status</th>
          <th style={{ padding: '0.75rem' }}>Last Login</th>
          <th style={{ padding: '0.75rem' }}>Actions</th>
        </tr>
      </thead>
      <tbody>
        {users.map(u => (
          <tr key={u.id} style={{ borderBottom: '1px solid var(--pf-t--global--border--color--default)' }}>
            <td style={{ padding: '0.75rem' }}>{u.email}</td>
            <td style={{ padding: '0.75rem' }}>{u.display_name}</td>
            <td style={{ padding: '0.75rem' }}>
              <Label color={u.status === 'active' ? 'green' : u.status === 'suspended' ? 'orange' : 'red'}>{u.status}</Label>
            </td>
            <td style={{ padding: '0.75rem' }}>{u.last_login_at ? new Date(u.last_login_at).toLocaleString() : '—'}</td>
            <td style={{ padding: '0.75rem' }}>
              {u.status === 'active' && (
                <Button variant="link" size="sm" onClick={() => suspend(u.id)}>Suspend</Button>
              )}
              {u.status === 'suspended' && (
                <Button variant="link" size="sm" onClick={() => activate(u.id)}>Activate</Button>
              )}
              {u.status !== 'deleted' && (
                <Button variant="link" size="sm" isDanger onClick={() => deleteUser(u.id)} style={{ marginLeft: '0.5rem' }}>Delete</Button>
              )}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
