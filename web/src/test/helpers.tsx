import { render } from '@testing-library/react';
import { User } from '../api/client';
import { AlertProvider } from '../contexts/AlertProvider';

// Test user fixtures
export const mockUser: User = {
  id: '123e4567-e89b-12d3-a456-426614174000',
  email: 'alice@example.com',
  display_name: 'Alice Engineer',
  groups: ['engineering'],
  platform_admin: false,
};

export const mockAdminUser: User = {
  id: '123e4567-e89b-12d3-a456-426614174001',
  email: 'admin@example.com',
  display_name: 'Admin User',
  groups: ['platform-admins'],
  // Effective platform-admin authority now comes from ReBAC (TM-004), not the group.
  platform_admin: true,
};

// Render helper that wraps components with AlertProvider
// Components that use useAuth should mock it in their test files with vi.mock()
export function renderWithAuth(ui: React.ReactElement) {
  return render(<AlertProvider>{ui}</AlertProvider>);
}
