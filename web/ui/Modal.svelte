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

<dialog
  bind:this={el}
  onclose={() => open && onclose?.()}
  onclick={(e) => e.target === el && onclose?.()}
  class="m-auto max-h-[calc(100dvh-2rem)] w-[min(28rem,calc(100vw-2rem))] overflow-y-auto rounded-xl border border-line-2 bg-surface-2 p-0 text-ink-2 shadow-[0_4px_32px_rgb(8_9_10/0.6)] backdrop:bg-black/60"
  aria-labelledby="{id}-title"
>
  {#if open}
    <div class="p-5">
      <div class="flex items-start gap-3">
        <div class="min-w-0 flex-1">
          <h2 id="{id}-title" class="text-base font-medium">{title}</h2>
          {#if subtitle}<p class="mt-0.5 truncate text-xs text-ink-3">{subtitle}</p>{/if}
        </div>
        <button
          type="button"
          onclick={() => onclose?.()}
          class="btn btn-ghost -mt-2 -mr-2 size-10 p-0"
          aria-label="Tutup"
        >
          <Icon name="x" size={16} />
        </button>
      </div>
      <div class="mt-4">{@render children?.()}</div>
    </div>
  {/if}
</dialog>
