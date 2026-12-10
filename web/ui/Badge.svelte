<script>
  import { STATUS_STYLE } from './api.js'
  let { status, n = null } = $props()
</script>

<span class="inline-flex items-center gap-1 rounded-full px-1.5 py-px text-[11px] font-medium ring-1 ring-inset {STATUS_STYLE[status] ?? 'bg-slate-500/10 text-slate-600 ring-slate-500/20'}">
  {status}{#if n !== null}<b class="font-semibold tabular-nums">{n}</b>{/if}
</span>
