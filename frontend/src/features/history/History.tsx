import { useCallback, useState } from 'react';
import {
  CartesianGrid,
  Legend,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { Notice } from '../../components/ui';
import { api, describeError } from '../../lib/api';
import { useResource } from '../hosts/useResource';

type Series = {
  from: string;
  to: string;
  interval_seconds: number;
  points: { time: string; values: Record<string, number | null> }[];
};

const ranges = {
  '15 minutes': 900,
  '1 hour': 3600,
  '6 hours': 21600,
  '24 hours': 86400,
  '7 days': 604800,
  '30 days': 2592000,
};
type Range = keyof typeof ranges;
type Unit = '%' | 'B' | 'B/s' | 'load';
type Chart = {
  title: string;
  unit: Unit;
  series: [metric: string, label: string][];
};
const colors = ['#b8a6ff', '#79d9b9', '#e9bd72'];

function charts(kind: 'host' | 'container', mount: string): Chart[] {
  const cpu: Chart = {
    title: 'CPU utilization',
    unit: '%',
    series: [['cpu_percent', 'CPU']],
  };
  return kind === 'host'
    ? [
        cpu,
        {
          title: 'Memory utilization',
          unit: '%',
          series: [['memory_percent', 'Memory']],
        },
        {
          title: 'Filesystem utilization',
          unit: '%',
          series: [['filesystem_percent:' + mount, mount]],
        },
        {
          title: 'System load',
          unit: 'load',
          series: [
            ['load_1', '1 min'],
            ['load_5', '5 min'],
            ['load_15', '15 min'],
          ],
        },
      ]
    : [
        cpu,
        {
          title: 'Memory usage',
          unit: 'B',
          series: [['memory_bytes', 'Memory']],
        },
        {
          title: 'Network activity',
          unit: 'B/s',
          series: [
            ['network_rx_bytes_per_second', 'Receive'],
            ['network_tx_bytes_per_second', 'Transmit'],
          ],
        },
        {
          title: 'Block I/O activity',
          unit: 'B/s',
          series: [
            ['block_read_bytes_per_second', 'Read'],
            ['block_write_bytes_per_second', 'Write'],
          ],
        },
      ];
}

function decode(value: unknown): Series {
  if (
    !value ||
    typeof value !== 'object' ||
    !('points' in value) ||
    !Array.isArray(value.points) ||
    !('interval_seconds' in value) ||
    typeof value.interval_seconds !== 'number' ||
    !('from' in value) ||
    typeof value.from !== 'string' ||
    !('to' in value) ||
    typeof value.to !== 'string'
  ) {
    throw new Error('Invalid historical series');
  }
  return value as Series;
}

function labelValue(value: number, unit: Unit, exact = false) {
  if ((unit === 'B' || unit === 'B/s') && !exact) {
    const scales = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
    let step = 0;
    while (value >= 1024 && step < scales.length - 1) {
      value /= 1024;
      step++;
    }
    return (
      value.toLocaleString(undefined, { maximumFractionDigits: 1 }) +
      ' ' +
      scales[step] +
      (unit === 'B/s' ? '/s' : '')
    );
  }
  const text = exact
    ? String(value)
    : value.toLocaleString(undefined, { maximumFractionDigits: 2 });
  return text + (unit === 'load' ? '' : unit === '%' ? '%' : ' ' + unit);
}

function MetricChart({
  chart,
  data,
  range,
}: {
  chart: Chart;
  data: Series;
  range: Range;
}) {
  const points = data.points.map((point) => ({
    time: Date.parse(point.time),
    ...point.values,
  }));
  const hasValues = chart.series.some(([key]) =>
    data.points.some((point) => point.values[key] != null),
  );
  return (
    <section className="panel host-form" aria-label={chart.title}>
      <h3 className="font-semibold">{chart.title}</h3>
      {!hasValues ? (
        <p className="muted">No samples in this range.</p>
      ) : (
        <div className="min-w-0" aria-label={chart.title + ' historical chart'}>
          <ResponsiveContainer
            width="100%"
            height={210}
            initialDimension={{ width: 360, height: 210 }}
          >
            <LineChart
              data={points}
              margin={{ top: 12, right: 12, left: 8, bottom: 8 }}
            >
              <CartesianGrid vertical={false} stroke="#2c2d3a" />
              <XAxis
                dataKey="time"
                minTickGap={35}
                tick={{ fontSize: 12, fill: '#a3a2b4' }}
                tickFormatter={(value: number) =>
                  ranges[range] >= 86400
                    ? new Date(value).toLocaleDateString(undefined, {
                        month: 'short',
                        day: 'numeric',
                      })
                    : new Date(value).toLocaleTimeString(undefined, {
                        hour: '2-digit',
                        minute: '2-digit',
                      })
                }
              />
              <YAxis
                width={68}
                tick={{ fontSize: 12, fill: '#a3a2b4' }}
                tickFormatter={(value: number) => labelValue(value, chart.unit)}
              />
              <Tooltip
                labelFormatter={(value) =>
                  new Date(Number(value)).toLocaleString()
                }
                formatter={(value) =>
                  typeof value === 'number'
                    ? labelValue(value, chart.unit, true)
                    : 'Unavailable'
                }
                filterNull={false}
                contentStyle={{
                  background: '#171821',
                  borderColor: '#2c2d3a',
                  borderRadius: 8,
                }}
              />
              {chart.series.length > 1 && <Legend />}
              {chart.series.map(([key, label], i) => (
                <Line
                  key={key}
                  dataKey={(point: Record<string, unknown>) => point[key]}
                  name={label}
                  stroke={colors[i % colors.length]}
                  strokeWidth={2}
                  connectNulls={false}
                  isAnimationActive={false}
                  dot={
                    data.points.filter((point) => point.values[key] != null)
                      .length <= 15
                  }
                />
              ))}
            </LineChart>
          </ResponsiveContainer>
        </div>
      )}
    </section>
  );
}

export default function History({
  kind,
  id,
  mounts = [],
}: {
  kind: 'host' | 'container';
  id: string;
  mounts?: string[];
}) {
  const [range, setRange] = useState<Range>('1 hour');
  const [mount, setMount] = useState('/');
  const filesystem = mounts.includes(mount) ? mount : (mounts[0] ?? '/');
  const definitions = charts(kind, filesystem);
  const metrics = definitions
    .flatMap((chart) => chart.series.map(([key]) => key))
    .map((key) => 'metric=' + encodeURIComponent(key))
    .join('&');
  const load = useCallback(
    (signal: AbortSignal) => {
      const end = Date.now();
      const params = new URLSearchParams(metrics);
      params.set('from', new Date(end - ranges[range] * 1000).toISOString());
      params.set('to', new Date(end).toISOString());
      return api(
        '/' +
          (kind === 'host' ? 'hosts' : 'containers') +
          '/' +
          encodeURIComponent(id) +
          '/metrics?' +
          params,
        decode,
        { signal },
      );
    },
    [kind, id, metrics, range],
  );
  const { data, error, reload } = useResource(load);

  return (
    <section className="dashboard-page" aria-label="Historical metrics">
      <header className="page-heading overview-heading">
        <div>
          <h2 className="text-xl font-semibold">Historical metrics</h2>
          {data && (
            <p className="muted">
              Bucket averages ·{' '}
              {data.interval_seconds >= 60
                ? data.interval_seconds / 60 + ' min'
                : data.interval_seconds + ' s'}{' '}
              per point
            </p>
          )}
        </div>
        <div className="host-actions host-form p-0">
          <label className="field">
            Time range
            <select
              value={range}
              onChange={(event) => setRange(event.target.value as Range)}
            >
              {(Object.keys(ranges) as Range[]).map((option) => (
                <option key={option}>{option}</option>
              ))}
            </select>
          </label>
          {kind === 'host' && mounts.length > 1 && (
            <label className="field">
              Filesystem
              <select
                value={filesystem}
                onChange={(event) => setMount(event.target.value)}
              >
                {mounts.map((item) => (
                  <option key={item}>{item}</option>
                ))}
              </select>
            </label>
          )}
          <button className="button self-end" type="button" onClick={reload}>
            Refresh history
          </button>
        </div>
      </header>
      {error !== undefined ? (
        <Notice error>
          {describeError(error)}{' '}
          <button className="text-link" onClick={reload}>
            Retry
          </button>
        </Notice>
      ) : !data ? (
        <Notice>Loading history…</Notice>
      ) : (
        <div className="overview-grid">
          {definitions.map((chart) => (
            <MetricChart
              key={chart.title}
              chart={chart}
              data={data}
              range={range}
            />
          ))}
        </div>
      )}
    </section>
  );
}
