<script>
  import { onMount } from 'svelte'
  import { api } from './api.js'
  import Icon from './Icon.svelte'

  let d = $state(null)
  let error = $state('')

  async function load() {
    try {
      d = await api('/api/ui/queue')
      error = ''
    } catch (e) {
      error = e.message
    }
  }
  onMount(() => {
    load()
    const t = setInterval(load, 10000)
    return () => clearInterval(t)
  })

  const CH = { wa: ['chat', 'WhatsApp'], email: ['mail', 'Email'] }
  const sum = (o, keys) => keys.reduce((a, k) => a + (o?.[k] ?? 0), 0)
  const DONE = ['sent', 'delivered', 'read']
  const fmtAge = (s) => (!s ? '–' : s < 90 ? `${s} dtk` : `${Math.round(s / 60)} mnt`)
  const fmtSec = (s) => (s == null ? '–' : s < 90 ? `${s.toFixed(1)} dtk` : `${Math.round(s / 60)} mnt`)
  const max = $derived(Math.max(1, ...(d?.hourly ?? []).map((h) => h.sent + h.failed)))
  const hourLabel = (h) => `${new Date(h + ':00:00Z').getHours().toString().padStart(2, '0')}:00`
</script>

<section class="card mb-4 overflow-hidden sm:mb-6">
  <div class="flex flex-wrap items-baseline gap-x-2 px-4 py-3">
    <h2 class="text-sm font-medium">Antrean pesan</h2>
    <span class="text-xs text-ink-3">24 jam terakhir</span>
  </div>

  {#if error}
    <p class="border-t border-line px-4 py-3 text-sm text-red-300" role="alert">
      Statistik antrean gagal dimuat: {error}. Dicoba lagi otomatis tiap 10 detik.
    </p>
  {:else if d}
    <div class="overflow-x-auto border-t border-line">
      <table class="w-full text-sm">
        <thead class="bg-surface-2">
          <tr>
            <th class="th">Kanal</th><th class="th px-1.5 sm:px-3 text-right">Antre</th><th
              class="th px-1.5 sm:px-3 hidden text-right sm:table-cell"
            >
              Mengirim
            </th><th class="th px-1.5 sm:px-3 text-right">Retry</th>
            <th class="th px-1.5 sm:px-3 text-right">Terkirim</th><th class="th px-1.5 sm:px-3 text-right">Gagal</th><th
              class="th px-1.5 sm:px-3 hidden text-right sm:table-cell"
            >
              Batal
            </th><th class="th px-1.5 sm:px-3 hidden text-right sm:table-cell">Tertua</th><th
              class="th px-1.5 sm:px-3 hidden text-right sm:table-cell"
            >
              Rata-rata kirim
            </th>
          </tr>
        </thead>
        <tbody class="divide-y divide-line">
          {#each Object.entries(CH) as [ch, [icon, label]]}
            {@const by = d.by_status[ch] ?? {}}
            {@const q = d.queue[ch] ?? {}}
            <tr class="tabular-nums">
              <td class="td">
                <span class="inline-flex items-center gap-1.5 font-medium text-ink-2">
                  <Icon name={icon} size={13} />{label}
                </span>
              </td>
              <td class="td px-1.5 sm:px-3 text-right font-semibold">{by.queued ?? 0}</td>
              <td class="td px-1.5 sm:px-3 hidden text-right font-semibold sm:table-cell">{by.sending ?? 0}</td>
              <td class="td px-1.5 sm:px-3 text-right font-semibold">{d.retrying[ch] ?? 0}</td>
              <td class="td px-1.5 sm:px-3 text-right font-semibold">{sum(by, DONE)}</td>
              <td class="td px-1.5 sm:px-3 text-right font-semibold {by.failed ? 'text-red-300' : ''}">
                {by.failed ?? 0}
              </td>
              <td class="td px-1.5 sm:px-3 hidden text-right font-semibold sm:table-cell">
                {sum(by, ['cancelled', 'skipped'])}
              </td>
              <td
                class="td px-1.5 sm:px-3 hidden text-right font-semibold sm:table-cell {q.oldest_age_seconds > 900
                  ? 'text-red-300'
                  : ''}"
              >
                {fmtAge(q.oldest_age_seconds)}
              </td>
              <td class="td px-1.5 sm:px-3 hidden text-right font-semibold sm:table-cell">
                {fmtSec(d.avg_send_seconds[ch])}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>

    <div class="grid border-t border-line lg:grid-cols-5 lg:divide-x lg:divide-line">
      <div class="px-4 py-2.5 lg:col-span-3">
        <div class="mb-1.5 flex items-center justify-between text-xs text-ink-3">
          <span>Terkirim dan gagal per jam</span>
          <span class="flex items-center gap-3">
            <span class="flex items-center gap-1"><i class="size-2 rounded-sm bg-emerald-400"></i>Terkirim</span><span
              class="flex items-center gap-1"
            >
              <i class="size-2 rounded-sm bg-red-400"></i>Gagal
            </span>
          </span>
        </div>
        <div class="flex h-16 items-end gap-0.5" role="img" aria-label="Throughput pesan 24 jam terakhir">
          {#each d.hourly as h}
            <div
              class="flex h-full flex-1 flex-col justify-end"
              title="{hourLabel(h.hour)}: terkirim {h.sent}, gagal {h.failed}"
            >
              <div class="bg-red-400" style="height:{(h.failed / max) * 100}%"></div>
              <div class="bg-emerald-400" style="height:{(h.sent / max) * 100}%"></div>
            </div>
          {/each}
        </div>
        <div class="mt-0.5 flex justify-between text-[10px] text-ink-3 tabular-nums">
          <span>{hourLabel(d.hourly[0].hour)}</span><span>{hourLabel(d.hourly[23].hour)}</span>
        </div>
      </div>
      <div class="px-4 py-2.5 lg:col-span-2">
        <div class="mb-1.5 text-xs text-ink-3">Error teratas</div>
        {#if d.top_errors.length}
          <ul class="max-h-24 space-y-0.5 overflow-y-auto text-xs">
            {#each d.top_errors as e}
              <li class="flex justify-between gap-3">
                <span class="truncate font-mono" title={e.error}>{e.error}</span><span
                  class="font-semibold tabular-nums"
                >
                  {e.count}
                </span>
              </li>
            {/each}
          </ul>
        {:else}
          <p class="text-xs text-ink-3">Tidak ada pengiriman gagal dalam 24 jam terakhir.</p>
        {/if}
      </div>
    </div>
  {:else}
    <p class="border-t border-line px-4 py-3 text-sm text-ink-3" role="status">Memuat statistik antrean…</p>
  {/if}
</section>
