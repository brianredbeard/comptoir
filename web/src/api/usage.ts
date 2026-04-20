const BASE_URL = '/api/v1';

export interface UsageData {
  label: string;
  input_tokens: number;
  output_tokens: number;
  total_cost_usd: number;
  request_count: number;
}

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const resp = await fetch(`${BASE_URL}${path}`, {
    ...options,
    credentials: 'include',
  });

  if (!resp.ok) {
    throw new Error(resp.statusText);
  }

  return resp.json();
}

export const usage = {
  queryByUser: (dateStart: string, dateEnd: string, userId?: string): Promise<{ data: UsageData[] }> => {
    const params = new URLSearchParams({ date_start: dateStart, date_end: dateEnd });
    if (userId) params.set('user_id', userId);
    return request(`/admin/usage/by-user?${params}`);
  },

  queryByWorkspace: (dateStart: string, dateEnd: string, workspaceId?: string): Promise<{ data: UsageData[] }> => {
    const params = new URLSearchParams({ date_start: dateStart, date_end: dateEnd });
    if (workspaceId) params.set('workspace_id', workspaceId);
    return request(`/admin/usage/by-workspace?${params}`);
  },

  queryByCostCenter: (dateStart: string, dateEnd: string, costCenter?: string): Promise<{ data: UsageData[] }> => {
    const params = new URLSearchParams({ date_start: dateStart, date_end: dateEnd });
    if (costCenter) params.set('cost_center', costCenter);
    return request(`/admin/usage/by-cost-center?${params}`);
  },

  queryByModel: (dateStart: string, dateEnd: string, modelId?: string): Promise<{ data: UsageData[] }> => {
    const params = new URLSearchParams({ date_start: dateStart, date_end: dateEnd });
    if (modelId) params.set('model_id', modelId);
    return request(`/admin/usage/by-model?${params}`);
  },

  exportCSV: async (dateStart: string, dateEnd: string): Promise<string> => {
    const params = new URLSearchParams({ date_start: dateStart, date_end: dateEnd, format: 'csv' });
    const resp = await fetch(`${BASE_URL}/admin/usage/export?${params}`, {
      credentials: 'include',
    });
    if (!resp.ok) throw new Error(resp.statusText);

    const blob = await resp.blob();
    return URL.createObjectURL(blob);
  },
};
