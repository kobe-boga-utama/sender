<script>
  // Pemilih tanggal + jam untuk jadwal kirim. Gaya mengikuti DateRangePicker.
  // value: 'YYYY-MM-DDTHH:mm' (waktu lokal, sama dengan format input datetime-local); '' = belum dipilih.
  import Icon from './Icon.svelte'
  import { ymd, parseYmd } from './DateRangePicker.svelte'

  let { value = $bindable(''), label = 'Tanggal dan jam kirim' } = $props()

  const WEEKDAYS = ['Mi', 'Se', 'Se', 'Ra', 'Ka', 'Ju', 'Sa']
  const HOURS = Array.from({ length: 24 }, (_, i) => i)
  const MINUTES = Array.from({ length: 12 }, (_, i) => i * 5)
  const pad = (n) => String(n).padStart(2, '0')
  const fmtFull = (s) =>
    parseYmd(s).toLocaleDateString('id-ID', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })
  const fmtMonth = (dt) => dt.toLocaleDateString('id-ID', { month: 'long', year: 'numeric' })
  const monthIdx = (dt) => dt.getFullYear() * 12 + dt.getMonth()
  const toValue = (d, h, m) => `${d}T${pad(h)}:${pad(m)}`
  const toDate = (v) => {
    const [d, t] = v.split('T')
    const [h, m] = t.split(':').map(Number)
    const dt = parseYmd(d)
    dt.setHours(h, m, 0, 0)
    return dt
  }

  // waktu terdekat yang masih bisa dipilih: kelipatan 5 menit berikutnya
  function nextSlot(from = new Date()) {
    const dt = new Date(from)
    dt.setSeconds(0, 0)
    dt.setMinutes(Math.floor(dt.getMinutes() / 5) * 5 + 5)
    return dt
  }

  let root
  let pop = $state()
  let open = $state(false)
  let day = $state('')
  let hour = $state(9)
  let minute = $state(0)
  let view = $state(new Date())
  let now = $state(new Date())
  let hourList = $state()
  let minuteList = $state()

  const today = $derived(ymd(now))
  const earliest = $derived(nextSlot(now))
  const picked = $derived(day ? toDate(toValue(day, hour, minute)) : null)
  const tooEarly = $derived(picked && picked < earliest)

  const text = $derived.by(() => {
    if (!value) return 'Pilih tanggal dan jam'
    const dt = toDate(value)
    const d = dt.toLocaleDateString('id-ID', { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' })
    return `${d} · ${pad(dt.getHours())}.${pad(dt.getMinutes())}`
  })

  // pilihan cepat
  const quick = $derived.by(() => {
    const at = (offsetDays, h, m = 0) => {
      const dt = new Date(now.getFullYear(), now.getMonth(), now.getDate() + offsetDays, h, m)
      return dt
    }
    const inHour = nextSlot(new Date(now.getTime() + 55 * 60000))
    const daysToMon = (8 - now.getDay()) % 7 || 7
    return [
      ['1 jam lagi', inHour],
      ['Besok 08.00', at(1, 8)],
      ['Besok 13.00', at(1, 13)],
      ['Senin 09.00', at(daysToMon, 9)],
    ]
  })

  function show() {
    now = new Date()
    const base = value ? toDate(value) : nextSlot(new Date(now.getTime() + 55 * 60000))
    day = ymd(base)
    hour = base.getHours()
    minute = Math.floor(base.getMinutes() / 5) * 5
    view = new Date(base.getFullYear(), base.getMonth(), 1)
    open = true
  }
  const close = () => (open = false)

  function commit(dt) {
    value = toValue(ymd(dt), dt.getHours(), dt.getMinutes())
    close()
  }
  function apply() {
    if (!picked || tooEarly) return
    commit(picked)
  }

  function pickDay(d) {
    if (d < today) return
    day = d
    // hari ini dengan jam yang sudah lewat: majukan ke waktu terdekat
    if (toDate(toValue(d, hour, minute)) < earliest) {
      hour = earliest.getHours()
      minute = earliest.getMinutes()
    }
  }

  const shift = (n) => (view = new Date(view.getFullYear(), view.getMonth() + n, 1))
  const canPrev = $derived(monthIdx(view) > monthIdx(now))

  // jam/menit yang sudah lewat untuk tanggal terpilih
  const hourOff = (h) => day === today && h < earliest.getHours() && ymd(earliest) === today
  const minuteOff = (m) => day && toDate(toValue(day, hour, m)) < earliest

  function weeks(month) {
    const first = new Date(month.getFullYear(), month.getMonth(), 1)
    const cells = []
    for (let i = 0; i < 42; i++) {
      const dt = new Date(first.getFullYear(), first.getMonth(), 1 - first.getDay() + i)
      cells.push({ d: ymd(dt), n: dt.getDate(), inMonth: dt.getMonth() === first.getMonth() })
    }
    return cells
  }

  $effect(() => {
    if (!open || !pop) return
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

  // gulir kolom jam/menit ke pilihan aktif saat dibuka
  $effect(() => {
    if (!open) return
    for (const el of [hourList, minuteList])
      el?.querySelector('[aria-selected=true]')?.scrollIntoView({ block: 'center' })
  })

  function onWindowDown(e) {
    if (open && root && !root.contains(e.target)) close()
  }
  function onKey(e) {
    if (open && e.key === 'Escape') close()
  }
</script>

<svelte:window onpointerdown={onWindowDown} onkeydown={onKey} />

<div class="relative w-full sm:w-auto" bind:this={root}>
  <button
    type="button"
    onclick={() => (open ? close() : show())}
    aria-haspopup="dialog"
    aria-expanded={open}
    aria-label={label}
    class="inline-flex min-h-9 w-full items-center gap-2 rounded-md border border-line-2 bg-transparent px-3 text-sm transition hover:bg-surface-2 sm:w-auto {open
      ? 'bg-surface-2'
      : ''} {value ? 'text-ink' : 'text-ink-3'}"
  >
    <span class="text-ink-3"><Icon name="calendar" size={14} /></span>
    <span class="tabular-nums">{text}</span>
    <span class="ml-auto text-ink-3 transition {open ? 'rotate-180' : ''}"><Icon name="chevron" size={14} /></span>
  </button>

  {#if open}
    <div
      role="dialog"
      aria-label="Pilih tanggal dan jam kirim"
      bind:this={pop}
      class="absolute bottom-full left-0 z-30 mb-2 flex max-h-[calc(100dvh-8rem)] w-max max-w-[calc(100vw-2rem)] flex-col overflow-auto rounded-xl border border-line-2 bg-surface-2 shadow-[0_4px_32px_rgb(8_9_10/0.6)]"
    >
      <!-- pilihan cepat -->
      <div class="flex gap-1 overflow-x-auto border-b border-line-2 p-2">
        {#each quick as [l, dt]}
          <button
            type="button"
            onclick={() => commit(dt)}
            class="min-h-9 rounded-md px-3 text-sm whitespace-nowrap text-ink-2 transition hover:bg-surface-3 hover:text-ink"
          >
            {l}
          </button>
        {/each}
      </div>

      <div class="flex flex-col sm:flex-row">
        <!-- kalender -->
        <div class="p-3 sm:p-4">
          <div class="mb-2 flex h-9 items-center justify-between">
            <button
              type="button"
              onclick={() => shift(-1)}
              disabled={!canPrev}
              class="btn btn-ghost size-8 p-0"
              aria-label="Bulan sebelumnya"
            >
              <Icon name="left" size={16} />
            </button>
            <span class="text-sm font-medium text-ink capitalize">{fmtMonth(view)}</span>
            <button
              type="button"
              onclick={() => shift(1)}
              class="btn btn-ghost size-8 p-0"
              aria-label="Bulan berikutnya"
            >
              <Icon name="right" size={16} />
            </button>
          </div>
          <div class="grid grid-cols-7">
            {#each WEEKDAYS as w}<div class="grid h-8 w-10 place-items-center text-xs text-ink-3">{w}</div>{/each}
            {#each weeks(view) as c (c.d)}
              {@const past = c.d < today}
              {@const sel = c.d === day && c.inMonth}
              <div class="py-0.5">
                <button
                  type="button"
                  disabled={past}
                  onclick={() => pickDay(c.d)}
                  aria-label={fmtFull(c.d)}
                  aria-pressed={sel}
                  class="grid h-9 w-10 place-items-center rounded-lg text-sm tabular-nums transition
                    {sel
                    ? 'bg-ink font-semibold text-canvas'
                    : past
                      ? 'cursor-default text-ink-3/50'
                      : `cursor-pointer hover:ring-1 hover:ring-line-2 hover:ring-inset ${c.d === today && c.inMonth ? 'font-semibold text-ink underline underline-offset-4' : c.inMonth ? 'text-ink' : 'text-ink-3'}`}"
                >
                  {c.n}
                </button>
              </div>
            {/each}
          </div>
        </div>

        <!-- jam -->
        <div class="flex flex-col border-t border-line-2 sm:border-t-0 sm:border-l">
          <div class="grid grid-cols-2 border-b border-line-2 text-center text-xs text-ink-3">
            <div class="py-2.5">Jam</div>
            <div class="py-2.5">Menit</div>
          </div>
          <div class="grid h-48 grid-cols-2 sm:h-auto sm:min-h-0 sm:flex-1">
            <div bind:this={hourList} role="listbox" aria-label="Jam" class="overflow-y-auto p-1.5 sm:max-h-72">
              {#each HOURS as h}
                {@const off = hourOff(h)}
                <button
                  type="button"
                  role="option"
                  aria-selected={h === hour}
                  disabled={off}
                  onclick={() => {
                    hour = h
                    if (minuteOff(minute)) minute = MINUTES.find((m) => !minuteOff(m)) ?? minute
                  }}
                  class="block h-8 w-14 rounded-md text-sm tabular-nums transition {h === hour
                    ? 'bg-ink font-semibold text-canvas'
                    : off
                      ? 'cursor-default text-ink-3/50'
                      : 'text-ink-2 hover:bg-surface-3 hover:text-ink'}"
                >
                  {pad(h)}
                </button>
              {/each}
            </div>
            <div
              bind:this={minuteList}
              role="listbox"
              aria-label="Menit"
              class="overflow-y-auto border-l border-line-2 p-1.5 sm:max-h-72"
            >
              {#each MINUTES as m}
                {@const off = minuteOff(m)}
                <button
                  type="button"
                  role="option"
                  aria-selected={m === minute}
                  disabled={off}
                  onclick={() => (minute = m)}
                  class="block h-8 w-14 rounded-md text-sm tabular-nums transition {m === minute
                    ? 'bg-ink font-semibold text-canvas'
                    : off
                      ? 'cursor-default text-ink-3/50'
                      : 'text-ink-2 hover:bg-surface-3 hover:text-ink'}"
                >
                  {pad(m)}
                </button>
              {/each}
            </div>
          </div>
        </div>
      </div>

      <!-- ringkasan + terapkan -->
      <div class="flex items-center gap-3 border-t border-line-2 px-4 py-3">
        <div class="min-w-0">
          <div class="text-xs text-ink-3">Dikirim pada</div>
          <div class="truncate text-sm font-medium tabular-nums {tooEarly ? 'text-ink-3' : ''}">
            {picked ? `${fmtFull(day)}, ${pad(hour)}.${pad(minute)}` : '–'}
          </div>
        </div>
        <button type="button" class="btn btn-primary ml-auto shrink-0" disabled={!picked || tooEarly} onclick={apply}>
          Terapkan
        </button>
      </div>
    </div>
  {/if}
</div>
