import { useState, useEffect } from 'react';
import { Bullseye, Button, SearchInput, Spinner } from '@patternfly/react-core';
import { Table, Thead, Tbody, Tr, Th, Td } from '@patternfly/react-table';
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
      <h2>Usage &amp; Costs</h2>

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

        <SearchInput
          placeholder="Filter..."
          value={filter}
          onChange={(_event, value) => setFilter(value)}
          onClear={() => setFilter('')}
          style={{ maxWidth: '200px' }}
        />

        <Button variant="secondary" onClick={handleExportCSV}>
          Export CSV
        </Button>
      </div>

      {loading ? (
        <Bullseye>
          <Spinner size="xl" />
        </Bullseye>
      ) : (
        <Table aria-label="Usage data" variant="compact">
          <Thead>
            <Tr>
              <Th modifier="nowrap">Label</Th>
              <Th modifier="nowrap" style={{ textAlign: 'right' }}>Input Tokens</Th>
              <Th modifier="nowrap" style={{ textAlign: 'right' }}>Output Tokens</Th>
              <Th modifier="nowrap" style={{ textAlign: 'right' }}>Total Cost (USD)</Th>
              <Th modifier="nowrap" style={{ textAlign: 'right' }}>Requests</Th>
            </Tr>
          </Thead>
          <Tbody>
            {data.length === 0 ? (
              <Tr>
                <Td colSpan={5} style={{ textAlign: 'center' }}>No usage data for selected period</Td>
              </Tr>
            ) : (
              data.map((row, idx) => (
                <Tr key={idx}>
                  <Td>{row.label}</Td>
                  <Td style={{ textAlign: 'right' }}>{row.input_tokens.toLocaleString()}</Td>
                  <Td style={{ textAlign: 'right' }}>{row.output_tokens.toLocaleString()}</Td>
                  <Td style={{ textAlign: 'right' }}>${row.total_cost_usd.toFixed(4)}</Td>
                  <Td style={{ textAlign: 'right' }}>{row.request_count}</Td>
                </Tr>
              ))
            )}
          </Tbody>
        </Table>
      )}
    </div>
  );
}
