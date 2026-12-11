<script>
  // Modal umum berbasis <dialog>: <Modal open={x} title="…" onclose={() => (x = false)}>isi</Modal>
  // Esc, klik backdrop, dan tombol × memanggil onclose.
  import Icon from './Icon.svelte'

  let { open = false, title = '', subtitle = '', onclose, children } = $props()
  const id = $props.id()
  let el = $state()

  $effect(() => {
    if (!el) return
    if (open && !el.open) {
      el.showModal()
      el.querySelector('input,textarea,select')?.focus()
    } else if (!open && el.open) el.close()
  })
</script>

<dialog bind:this={el} onclose={() => open && onclose?.()} onclick={(e) => e.target === el && onclose?.()}
  class="m-auto w-[min(28rem,calc(100vw-2rem))] rounded-xl border border-line bg-surface p-0 text-ink shadow-xl backdrop:bg-black/40 backdrop:backdrop-blur-[1px]"
  aria-labelledby="{id}-title">
  {#if open}
    <div class="p-5">
      <div class="flex items-start gap-3">
        <div class="min-w-0 flex-1">
          <h2 id="{id}-title" class="text-base font-semibold tracking-tight">{title}</h2>
          {#if subtitle}<p class="mt-0.5 truncate text-xs text-ink-3">{subtitle}</p>{/if}
        </div>
        <button type="button" onclick={() => onclose?.()} class="btn btn-ghost -mt-1 -mr-2 p-1.5" aria-label="Tutup"><Icon name="x" size={16} /></button>
      </div>
      <div class="mt-4">{@render children?.()}</div>
    </div>
  {/if}
</dialog>
