<script>
  // Dropdown pilih-satu bergaya sama dengan StatusFilter (Riwayat).
  // options: [{ value, label, hint?, dot? }] atau { divider: true } sebagai pemisah.
  // align="right" untuk dropdown di ujung kanan agar popover tidak keluar layar.
  // id dipasang di tombol pemicu agar bisa dihubungkan dengan <label for>; icon = ikon di kiri teks.
  import { tick } from 'svelte'
  import Icon from './Icon.svelte'

  let { options = [], value = '', label = 'Pilih', align = 'left', id, icon, onchange } = $props()

  let root, trigger
  let list = $state()
  let open = $state(false)

  const current = $derived(options.find((o) => !o.divider && o.value === value))

  async function show() {
    open = true
    await tick()
    const items = [...list.querySelectorAll('[role=option]')]
    ;(items.find((el) => el.getAttribute('aria-selected') === 'true') ?? items[0])?.focus()
  }
  function close(refocus = true) {
    open = false
    if (refocus) trigger?.focus()
  }
  function pick(v) {
    if (v !== value) onchange?.(v)
    close()
  }

  function onWindowDown(e) {
    if (open && root && !root.contains(e.target)) close(false)
  }
  function onListKey(e) {
    const items = [...list.querySelectorAll('[role=option]')]
    const i = items.indexOf(document.activeElement)
    const go = (n) => {
      e.preventDefault()
      items[(n + items.length) % items.length]?.focus()
    }
    if (e.key === 'ArrowDown') go(i + 1)
    else if (e.key === 'ArrowUp') go(i - 1)
    else if (e.key === 'Home') go(0)
    else if (e.key === 'End') go(items.length - 1)
    else if (e.key === 'Escape') {
      e.preventDefault()
      close()
    } else if (e.key === 'Tab') close(false)
  }
  function onTriggerKey(e) {
    if (!open && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      e.preventDefault()
      show()
    }
  }
</script>

<svelte:window onpointerdown={onWindowDown} />

<div class="relative" bind:this={root}>
  <button
    type="button"
    {id}
    bind:this={trigger}
    onclick={() => (open ? close() : show())}
    onkeydown={onTriggerKey}
    aria-haspopup="listbox"
    aria-expanded={open}
    aria-label="{label}: {current?.label ?? ''}"
    class="inline-flex min-h-9 w-full min-w-44 items-center gap-2 rounded-md border border-line-2 bg-transparent px-3 text-sm transition hover:bg-surface-2 {open
      ? 'bg-surface-2'
      : ''}"
  >
    {#if icon}<span class="shrink-0 text-ink-3"><Icon name={icon} size={15} /></span>{/if}
    {#if value && current?.dot}<span class="size-2 shrink-0 rounded-full {current.dot}"></span>{/if}
    <span class="{value ? 'text-ink' : 'text-ink-3'} min-w-0 flex-1 truncate text-left">{current?.label ?? ''}</span>
    <span class="text-ink-3"><Icon name="updown" size={14} /></span>
  </button>

  {#if open}
    <!-- svelte-ignore a11y_interactive_supports_focus -->
    <div
      role="listbox"
      aria-label={label}
      bind:this={list}
      onkeydown={onListKey}
      class="absolute top-full {align === 'right'
        ? 'right-0'
        : 'left-0'} z-30 mt-2 max-h-80 w-64 min-w-full max-w-[calc(100vw-2rem)] overflow-y-auto rounded-xl border border-line-2 bg-surface-2 p-1.5 shadow-[0_4px_32px_rgb(8_9_10/0.6)]"
    >
      {#each options as o}
        {#if o.divider}
          <div class="my-1 border-t border-line-2"></div>
        {:else}
          {@const on = o.value === value}
          <button
            type="button"
            role="option"
            aria-selected={on}
            onclick={() => pick(o.value)}
            class="flex min-h-10 w-full items-center gap-2.5 rounded-md px-2.5 text-sm transition hover:bg-surface-3 focus-visible:bg-surface-3 focus-visible:outline-none {on
              ? 'font-medium text-ink'
              : 'text-ink-2'}"
          >
            <span class="grid size-4 shrink-0 place-items-center text-ink">
              {#if on}<Icon name="check" size={14} />{/if}
            </span>
            {#if o.dot}<span class="size-2 shrink-0 rounded-full {o.dot}"></span>{/if}
            <span class="min-w-0 flex-1 truncate text-left">{o.label}</span>
            {#if o.hint}<span class="shrink-0 font-mono text-[10px] text-ink-3">{o.hint}</span>{/if}
          </button>
        {/if}
      {/each}
    </div>
  {/if}
</div>
