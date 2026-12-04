<script setup lang="ts">
/**
 * PC dashboard bar chart (Premium Maroon) — dashboard-only component.
 *
 * Renders REAL data passed in by the parent view; this component performs no
 * fetching and fabricates nothing. When `labels`/`values` are empty the parent
 * is expected to show its own unavailable/empty state instead of mounting us.
 *
 * Colours come from design/design-tokens.json (premium-maroon) and mirror
 * the mockdesign bar gradient (0deg #8B2635 -> #DC926D).
 */
import { computed } from 'vue'
import { Bar } from 'vue-chartjs'
import {
  Chart as ChartJS,
  BarElement,
  CategoryScale,
  LinearScale,
  Legend,
  Tooltip,
  type ChartConfiguration,
} from 'chart.js'
import { formatRupiah } from '@/utils/format'

ChartJS.register(BarElement, CategoryScale, LinearScale, Tooltip, Legend)

const props = withDefaults(
  defineProps<{
    labels: string[]
    values: number[]
    datasets?: { label: string; values: number[] }[]
    tooltipDates?: string[]
    /** Screen-reader/visible context for the figure (bound as aria-label). */
    figureLabel: string
    valueFormat?: 'rupiah' | 'plain'
  }>(),
  { valueFormat: 'plain' },
)

const data = computed(() => ({
  labels: props.labels,
  datasets: (props.datasets?.length ? props.datasets : [{ label: props.figureLabel, values: props.values }]).map((dataset, datasetIndex) => ({
      label: dataset.label,
      data: dataset.values,
      yAxisID: dataset.label === 'Jumlah Order' ? 'yCount' : 'y',
      borderRadius: 5,
      borderSkipped: false,
      maxBarThickness: 34,
      backgroundColor: ['#B44955', '#D8A66C', '#57A38B', '#7C83C5'][datasetIndex % 4],
      hoverBackgroundColor: '#F2D0AB',
    })),
}))

const options = computed<ChartConfiguration<'bar'>['options']>(() => ({
  responsive: true,
  maintainAspectRatio: false,
  interaction: { mode: 'index', intersect: false },
  scales: {
    x: {
      grid: { display: false },
      border: { color: '#68434A' },
      ticks: { color: '#C3A6A7', font: { size: 11 }, maxRotation: 45, minRotation: 0, autoSkip: true, maxTicksLimit: 12 },
    },
    y: {
      beginAtZero: true,
      grid: { color: 'rgba(84, 48, 57, 0.55)' },
      border: { display: false },
      ticks: {
        color: '#C3A6A7',
        font: { size: 11 },
        callback: (value) =>
          props.valueFormat === 'rupiah'
            ? formatRupiah(Number(value)).replace(/,00$/, '')
            : String(value),
      },
    },
    yCount: {
      position: 'right',
      beginAtZero: true,
      grid: { drawOnChartArea: false },
      border: { display: false },
      ticks: { color: '#C3A6A7', precision: 0, font: { size: 10 } },
    },
  },
  plugins: {
    legend: { display: true, labels: { color: '#C3A6A7', usePointStyle: true, boxWidth: 8 } },
    tooltip: {
      backgroundColor: '#392027',
      titleColor: '#FFF5EC',
      bodyColor: '#F2D0AB',
      borderColor: '#543039',
      borderWidth: 1,
      padding: 10,
      callbacks: {
        title: (items) => props.tooltipDates?.[items[0]?.dataIndex ?? -1] ?? items[0]?.label ?? '',
        label: (item) => ` ${item.dataset.label}: ${item.dataset.label === 'Jumlah Order' ? Number(item.parsed.y ?? 0).toLocaleString('id-ID') : props.valueFormat === 'rupiah' ? formatRupiah(Number(item.parsed.y ?? 0)) : item.parsed.y}`,
      },
    },
  },
}))
</script>

<template>
  <figure class="m-0 h-[220px] w-full min-w-0" role="img" :aria-label="figureLabel">
    <Bar :data="data" :options="options" />
  </figure>
</template>
