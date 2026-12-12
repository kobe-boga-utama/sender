<script module>
  // Pilihan periode: preset relatif (ikut bergeser setiap hari) atau rentang tanggal khusus.
  export const PRESETS = [
    ['all', 'Semua waktu'],
    ['today', 'Hari ini'],
    ['yesterday', 'Kemarin'],
    ['7d', '7 hari terakhir'],
    ['30d', '30 hari terakhir'],
    ['month', 'Bulan ini'],
    ['lastmonth', 'Bulan lalu'],
  ]
  export const RANGE_KEYS = [...PRESETS.map(([k]) => k), 'custom']

  export const ymd = (dt) =>
    `${dt.getFullYear()}-${String(dt.getMonth() + 1).padStart(2, '0')}-${String(dt.getDate()).padStart(2, '0')}`
  export const parseYmd = (s, add = 0) => {
    const [y, m, d] = s.split('-').map(Number)
    return new Date(y, m - 1, d + add)
  }

  // range → [dari, sampai] (YYYY-MM-DD, inklusif; null = tanpa batas)
  export function resolveRange(range, from, to) {
    const t = new Date()
    const y = t.getFullYear()
    const m = t.getMonth()
    const d = t.getDate()
    const at = (yy, mm, dd) => ymd(new Date(yy, mm, dd))
    switch (range) {
      case 'today':
        return [at(y, m, d), at(y, m, d)]
      case 'yesterday':
        return [at(y, m, d - 1), at(y, m, d - 1)]
      case '7d':
        return [at(y, m, d - 6), at(y, m, d)]
      case '30d':
        return [at(y, m, d - 29), at(y, m, d)]
      case 'month':
        return [at(y, m, 1), at(y, m, d)]
      case 'lastmonth':
        return [at(y, m - 1, 1), at(y, m, 0)]
      case 'custom':
        return [from || null, to || null]
      default:
        return [null, null]
    }
  }
</script>

<script>
  import Icon from './Icon.svelte'

  // maxDays > 0: hanya tanggal dalam masa simpan riwayat (mis. 7 hari terakhir) yang bisa dipilih
  let { range = 'all', from = '', to = '', maxDays = 0, onchange } = $props()

  const WEEKDAYS = ['Mi', 'Se', 'Se', 'Ra', 'Ka', 'Ju', 'Sa']
  const fmtDay = (s) => parseYmd(s).toLocaleDateString('id-ID', { weekday: 'short', day: 'numeric', month: 'short' })
  const fmtFull = (s) =>
    parseYmd(s).toLocaleDateString('id-ID', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })
  const fmtMonth = (dt) => dt.toLocaleDateString('id-ID', { month: 'long', year: 'numeric' })
  const daysBetween = (a, b) => Math.round((parseYmd(b) - parseYmd(a)) / 864e5) + 1

  let root
  let pop = $state()
  let open = $state(false)
  let start = $state(null) // rentang yang sedang dipilih di kalender
  let end = $state(null)
  let hover = $state(null)
  let view = $state(new Date()) // tanggal 1 bulan kiri
  let today = $state(ymd(new Date()))

  const current = $derived(resolveRange(range, from, to))

  // teks tombol: "Jum, 4 Des – Kam, 10 Des 2026"
  const label = $derived.by(() => {
    const [f, t] = current
    if (!f && !t) return 'Semua waktu'
    const year = (s) => parseYmd(s).getFullYear()
    if (f && t) {
      if (f === t) return `${fmtDay(f)} ${year(f)}`
      return year(f) === year(t)
        ? `${fmtDay(f)} – ${fmtDay(t)} ${year(t)}`
        : `${fmtDay(f)} ${year(f)} – ${fmtDay(t)} ${year(t)}`
    }
    return f ? `Sejak ${fmtDay(f)} ${year(f)}` : `Sampai ${fmtDay(t)} ${year(t)}`
  })

  const monthIdx = (dt) => dt.getFullYear() * 12 + dt.getMonth()
  // tanggal paling awal yang masih tersimpan
  const minDay = $derived(
    maxDays > 0
      ? ymd(
          new Date(
            parseYmd(today).getFullYear(),
            parseYmd(today).getMonth(),
            parseYmd(today).getDate() - (maxDays - 1),
          ),
        )
      : '',
  )
  // masa simpan pendek (≤ 2 bulan kalender): tampilkan bulan-bulan itu saja, tanpa navigasi
  const fixed = $derived(minDay !== '' && monthIdx(parseYmd(today)) - monthIdx(parseYmd(minDay)) <= 1)
  const months = $derived.by(() => {
    if (fixed) {
      const a = parseYmd(minDay)
      const b = parseYmd(today)
      const out = [new Date(a.getFullYear(), a.getMonth(), 1)]
      if (monthIdx(b) !== monthIdx(a)) out.push(new Date(b.getFullYear(), b.getMonth(), 1))
      return out
    }
    return [view, new Date(view.getFullYear(), view.getMonth() + 1, 1)]
  })
  const canNext = $derived(monthIdx(view) < monthIdx(new Date()))
  const canPrev = $derived(!minDay || monthIdx(view) > monthIdx(parseYmd(minDay)))
  const blocked = (d) => d > today || (minDay !== '' && d < minDay)
  // preset yang awalnya masih dalam masa simpan
  const presets = $derived(PRESETS.filter(([k]) => k === 'all' || !minDay || resolveRange(k)[0] >= minDay))

  function show() {
    today = ymd(new Date())
    ;[start, end] = current
    if (start && !end) end = today
    hover = null
    const base = start ? parseYmd(start) : new Date()
    view = new Date(base.getFullYear(), base.getMonth(), 1)
    if (minDay && view < parseYmd(minDay))
      view = new Date(parseYmd(minDay).getFullYear(), parseYmd(minDay).getMonth(), 1)
    open = true
  }
  const close = () => (open = false)

  $effect(() => {
    if (!open || !pop) return
    // geser popover ke kiri bila melewati tepi kanan layar
    const fit = () => {
      pop.style.transform = ''
      const over = pop.getBoundingClientRect().right - (window.innerWidth - 16)
      const room = Math.max(0, root.getBoundingClientRect().left - 16)
      if (over > 0) pop.style.transform = `translateX(${-Math.min(over, room)}px)`
    }
    fit()
    window.addEventListener('resize', fit)
    return () => window.removeEventListener('resize', fit)
  })
  const shift = (n) => (view = new Date(view.getFullYear(), view.getMonth() + n, 1))

  function pickPreset(k) {
    onchange?.(k, '', '')
    close()
  }

  function pickDay(d) {
    if (blocked(d)) return
    if (start && !end) {
      if (d < start) {
        start = d
        return
      }
      end = d
      onchange?.('custom', start, end)
      close()
      return
    }
    start = d
    end = null
  }

  // 6 minggu × 7 hari, dimulai hari Minggu
  function weeks(month) {
    const first = new Date(month.getFullYear(), month.getMonth(), 1)
    const cells = []
    for (let i = 0; i < 42; i++) {
      const dt = new Date(first.getFullYear(), first.getMonth(), 1 - first.getDay() + i)
      cells.push({
        d: ymd(dt),
        n: dt.getDate(),
        inMonth: dt.getMonth() === first.getMonth(),
        col: i % 7,
        last: new Date(dt.getFullYear(), dt.getMonth(), dt.getDate() + 1).getDate() === 1,
      })
    }
    return cells
  }

  // ujung rentang yang terlihat (pratinjau saat memilih tanggal akhir)
  const lo = $derived(start)
  const hi = $derived(end ?? (start && hover && hover >= start ? hover : start))

  function cellState(c) {
    if (!c.inMonth) return { band: false, edge: false }
    const inRange = lo && hi && c.d >= lo && c.d <= hi
    const edge = c.d === lo || c.d === hi
    return {
      edge: inRange && edge,
      band: inRange && lo !== hi,
      roundL: c.d === lo || c.col === 0 || c.n === 1,
      roundR: c.d === hi || c.col === 6 || c.last,
    }
  }

  function onWindowDown(e) {
    if (open && root && !root.contains(e.target)) close()
  }
  function onKey(e) {
    if (open && e.key === 'Escape') close()
  }
</script>

<svelte:window onpointerdown={onWindowDown} onkeydown={onKey} />

<div class="relative" bind:this={root}>
  <button
    type="button"
    onclick={() => (open ? close() : show())}
    aria-haspopup="dialog"
    aria-expanded={open}
    class="inline-flex min-h-9 items-center gap-2 rounded-md border border-line-2 bg-transparent px-3 text-sm text-ink transition hover:bg-surface-2 {open
      ? 'bg-surface-2'
      : ''}"
  >
    <span class="text-ink-3"><Icon name="calendar" size={14} /></span>
    <span class="tabular-nums">{label}</span>
    <span class="text-ink-3 transition {open ? 'rotate-180' : ''}"><Icon name="chevron" size={14} /></span>
  </button>

  {#if open}
    <div
      role="dialog"
      aria-label="Pilih periode"
      bind:this={pop}
      class="absolute top-full left-0 z-30 mt-2 flex max-h-[calc(100dvh-8rem)] w-max max-w-[calc(100vw-2rem)] flex-col overflow-auto rounded-xl border border-line-2 bg-surface-2 shadow-[0_4px_32px_rgb(8_9_10/0.6)] sm:flex-row"
    >
      <!-- preset -->
      <div
        class="flex shrink-0 gap-1 overflow-x-auto border-b border-line-2 p-2 sm:w-44 sm:flex-col sm:border-r sm:border-b-0"
      >
        {#each presets as [k, text]}
          <button
            type="button"
            onclick={() => pickPreset(k)}
            class="min-h-10 rounded-md px-3 text-left text-sm whitespace-nowrap transition {range === k
              ? 'bg-surface-3 font-medium text-ink'
              : 'text-ink-2 hover:bg-surface-3 hover:text-ink'}"
          >
            {text}
          </button>
        {/each}
      </div>

      <div class="min-w-0">
        <!-- ringkasan pilihan -->
        <div class="flex items-center gap-3 border-b border-line-2 px-4 py-3 sm:px-5">
          <div>
            <div class="text-xs text-ink-3">Dari</div>
            <div class="text-sm font-medium tabular-nums">{start ? fmtDay(start) : '–'}</div>
          </div>
          <span class="text-ink-3"><Icon name="arrow" size={14} /></span>
          <div>
            <div class="text-xs text-ink-3">Sampai</div>
            <div
              class="text-sm font-medium tabular-nums {start && !end ? 'text-ink underline underline-offset-4' : ''}"
            >
              {end ? fmtDay(end) : start ? 'Pilih tanggal' : '–'}
            </div>
          </div>
          {#if start && end}
            <span class="chip ml-auto tabular-nums">{daysBetween(start, end)} hari</span>
          {:else if !start}
            <span class="ml-auto text-xs text-ink-3">Semua waktu</span>
          {/if}
        </div>

        <!-- kalender -->
        <div
          class="flex gap-8 p-3 sm:p-4 sm:px-5 {fixed ? 'flex-col lg:flex-row' : ''}"
          role="presentation"
          onpointerleave={() => (hover = null)}
        >
          {#each months as month, mi}
            <div class={mi === 1 && !fixed ? 'hidden lg:block' : ''}>
              <div class="mb-2 flex h-9 items-center justify-between">
                {#if mi === 0 && !fixed}
                  <button
                    type="button"
                    onclick={() => shift(-1)}
                    disabled={!canPrev}
                    class="btn btn-ghost size-8 p-0"
                    aria-label="Bulan sebelumnya"
                  >
                    <Icon name="left" size={16} />
                  </button>
                {:else}<span class="size-8"></span>{/if}
                <span class="text-sm font-medium text-ink capitalize">{fmtMonth(month)}</span>
                <!-- tombol "berikutnya": di bulan kanan (layar lebar) atau bulan kiri (layar kecil) -->
                {#if !fixed}
                  <button
                    type="button"
                    onclick={() => shift(1)}
                    disabled={!canNext}
                    aria-label="Bulan berikutnya"
                    class="btn btn-ghost size-8 p-0 {mi === 0 ? 'lg:invisible' : ''}"
                  >
                    <Icon name="right" size={16} />
                  </button>
                {:else}<span class="size-8"></span>{/if}
              </div>
              <div class="grid grid-cols-7">
                {#each WEEKDAYS as w}<div class="grid h-8 w-10 place-items-center text-xs text-ink-3">{w}</div>{/each}
                {#each weeks(month) as c (c.d)}
                  {@const s = cellState(c)}
                  {@const future = blocked(c.d)}
                  <div class="py-0.5">
                    <div
                      class="h-9 {s.band ? 'bg-surface-3' : ''} {s.band && s.roundL ? 'rounded-l-lg' : ''} {s.band &&
                      s.roundR
                        ? 'rounded-r-lg'
                        : ''}"
                    >
                      <button
                        type="button"
                        disabled={future}
                        onclick={() => pickDay(c.d)}
                        onpointerenter={() => (hover = c.d)}
                        aria-label={fmtFull(c.d)}
                        aria-pressed={s.edge}
                        class="grid h-9 w-10 place-items-center rounded-lg text-sm tabular-nums transition
                          {s.edge
                          ? 'bg-ink font-semibold text-canvas'
                          : future
                            ? 'cursor-default text-ink-3/50'
                            : `cursor-pointer hover:ring-1 hover:ring-line-2 hover:ring-inset ${c.d === today && c.inMonth ? 'font-semibold text-ink underline underline-offset-4' : c.inMonth ? 'text-ink' : 'text-ink-3'}`}"
                      >
                        {c.n}
                      </button>
                    </div>
                  </div>
                {/each}
              </div>
            </div>
          {/each}
        </div>
        {#if maxDays > 0}
          <p class="border-t border-line-2 px-4 py-2.5 text-xs text-ink-3 sm:px-5">
            Riwayat disimpan {maxDays} hari, jadi hanya {maxDays} hari terakhir yang bisa dipilih.
          </p>
        {/if}
      </div>
    </div>
  {/if}
</div>
