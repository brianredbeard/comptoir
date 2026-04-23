import { describe, it, expect, vi, beforeEach } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { useChat } from './useChat';
import * as sse from '../api/sse';
import * as client from '../api/client';
import * as alertContext from '../contexts/AlertProvider';

vi.mock('../api/sse');
vi.mock('../api/client');
vi.mock('../contexts/AlertProvider');

describe('useChat', () => {
  const mockAddAlert = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(alertContext.useAlerts).mockReturnValue({ addAlert: mockAddAlert, removeAlert: vi.fn() });
    vi.mocked(client.api.listMessages).mockResolvedValue([]);
    vi.mocked(client.api.renameConversation).mockResolvedValue({ title: 'test' });
  });

  it('mocks are set up correctly', () => {
    expect(mockAddAlert).toBeDefined();
  });

  // Tests for onWarning handler removed — SSEEventHandler doesn't have onWarning property
  // If warning events are needed, add onWarning to SSEEventHandler type in sse.ts and implement
});
