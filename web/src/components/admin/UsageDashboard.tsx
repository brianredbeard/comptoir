import { useState, useEffect } from 'react';
import { Button } from '@patternfly/react-core';
import { usage, UsageData } from '../../api/usage';

type ViewMode = 'user' | 'workspace' | 'cost-center' | 'model';

export function UsageDashboard() {
  const [viewMode, setViewMode] = useState<ViewMode>('user');
  const [data, setData] = useState<UsageData[]>([]);
  const [dateStart, setDateStart] = useState(() => {
    const d = new Date();
    d.setDate(1); // First day of current month
    return d.toISOString().split('T')[0];
  });
  const [dateEnd, setDateEnd] = useState(() => {
    const d = new Date();
    return d.toISOString().split('T')[0];
  });
  const [filter, setFilter] = useState('');
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    const fetchData = async () => {
      setLoading(true);
      try {
        let result;
        switch (viewMode) {
          case 'user':
            result = await usage.queryByUser(dateStart, dateEnd, filter || undefined);
            break;
          case 'workspace':
            result = await usage.queryByWorkspace(dateStart, dateEnd, filter || undefined);
            break;
          case 'cost-center':
            result = await usage.queryByCostCenter(dateStart, dateEnd, filter || undefined);
            break;
          case 'model':
            result = await usage.queryByModel(dateStart, dateEnd, filter || undefined);
            break;
        }
        setData(result.data || []);
      } catch (err) {
        console.error('Failed to fetch usage data:', err);
        setData([]);
      } finally {
        setLoading(false);
      }
    };

    fetchData();
  }, [viewMode, dateStart, dateEnd, filter]);

  const handleExportCSV = async () => {
    try {
      const url = await usage.exportCSV(dateStart, dateEnd);
      const link = document.createElement('a');
      link.href = url;
      link.download = `usage-export-${dateStart}-to-${dateEnd}.csv`;
      link.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      console.error('Failed to export CSV:', err);
    }
  };

  return (
    <div>
      <h2>Usage & Costs</h2>

      <div style={{ marginBottom: '1rem', display: 'flex', gap: '1rem', alignItems: 'center', flexWrap: 'wrap' }}>
        <label>
          View:
          <select value={viewMode} onChange={(e) => setViewMode(e.target.value as ViewMode)} style={{ marginLeft: '0.5rem' }}>
            <option value="user">By User</option>
            <option value="workspace">By Workspace</option>
            <option value="cost-center">By Cost Center</option>
            <option value="model">By Model</option>
          </select>
        </label>

        <label>
          Start:
          <input
            type="date"
            value={dateStart}
            onChange={(e) => setDateStart(e.target.value)}
            style={{ marginLeft: '0.5rem' }}
          />
        </label>

        <label>
          End:
          <input
            type="date"
            value={dateEnd}
            onChange={(e) => setDateEnd(e.target.value)}
            style={{ marginLeft: '0.5rem' }}
          />
        </label>

        <input
          type="text"
          placeholder="Filter..."
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          style={{ width: '200px' }}
        />

        <Button variant="secondary" onClick={handleExportCSV}>
          Export CSV
        </Button>
      </div>

      {loading ? (
        <p>Loading...</p>
      ) : (
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr>
              <th style={{ textAlign: 'left', padding: '0.5rem', borderBottom: '2px solid #ccc' }}>Label</th>
              <th style={{ textAlign: 'right', padding: '0.5rem', borderBottom: '2px solid #ccc' }}>Input Tokens</th>
              <th style={{ textAlign: 'right', padding: '0.5rem', borderBottom: '2px solid #ccc' }}>Output Tokens</th>
              <th style={{ textAlign: 'right', padding: '0.5rem', borderBottom: '2px solid #ccc' }}>Total Cost (USD)</th>
              <th style={{ textAlign: 'right', padding: '0.5rem', borderBottom: '2px solid #ccc' }}>Requests</th>
            </tr>
          </thead>
          <tbody>
            {data.length === 0 ? (
              <tr>
                <td colSpan={5} style={{ padding: '1rem', textAlign: 'center' }}>No usage data for selected period</td>
              </tr>
            ) : (
              data.map((row, idx) => (
                <tr key={idx}>
                  <td style={{ padding: '0.5rem', borderBottom: '1px solid #eee' }}>{row.label}</td>
                  <td style={{ padding: '0.5rem', borderBottom: '1px solid #eee', textAlign: 'right' }}>{row.input_tokens.toLocaleString()}</td>
                  <td style={{ padding: '0.5rem', borderBottom: '1px solid #eee', textAlign: 'right' }}>{row.output_tokens.toLocaleString()}</td>
                  <td style={{ padding: '0.5rem', borderBottom: '1px solid #eee', textAlign: 'right' }}>${row.total_cost_usd.toFixed(4)}</td>
                  <td style={{ padding: '0.5rem', borderBottom: '1px solid #eee', textAlign: 'right' }}>{row.request_count}</td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      )}
    </div>
  );
}
