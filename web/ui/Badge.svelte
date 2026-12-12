<script>
  import { STATUS_STYLE } from './api.js'
  let { status, n = null } = $props()
</script>

<span
  class="inline-flex items-center gap-1 rounded px-1.5 py-px text-[11px] font-medium ring-1 ring-inset {STATUS_STYLE[
    status
  ] ?? 'bg-white/5 text-ink-2 ring-white/10'}"
>
  {status}{#if n !== null}<b class="font-semibold tabular-nums">{n}</b>{/if}
</span>
