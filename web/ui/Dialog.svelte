<script>
  import { tick } from 'svelte'
  import { dlg } from './dialog.svelte.js'

  let el = $state()
  let input = $state()
  let value = $state('')
  let error = $state('')
  const d = $derived(dlg.current)

  $effect(() => {
    if (d && el && !el.open) {
      value = d.value ?? ''
      error = ''
      el.showModal()
      tick().then(() => (d.kind === 'prompt' ? input?.select() : el.querySelector('[data-ok]')?.focus()))
    }
  })

  function close(result) {
    const cur = dlg.current
    if (!cur) return
    dlg.current = null
    el?.open && el.close()
    cur.resolve(result)
  }
  const cancel = () => close(d?.kind === 'prompt' ? null : false)

  function ok(e) {
    e?.preventDefault()
    if (d.kind === 'prompt') {
      const v = value.trim()
      const msg = d.validate?.(v)
      if (msg) return (error = msg)
      return close(v)
    }
    close(true)
  }
</script>

<dialog
  bind:this={el}
  oncancel={(e) => (e.preventDefault(), cancel())}
  onclick={(e) => e.target === el && cancel()}
  class="m-auto w-[min(26rem,calc(100vw-2rem))] rounded-xl border border-line-2 bg-surface-2 p-0 text-ink-2 shadow-[0_4px_32px_rgb(8_9_10/0.6)] backdrop:bg-black/60"
  aria-labelledby="dlg-title"
>
  {#if d}
    <form onsubmit={ok} class="p-5">
      <h2 id="dlg-title" class="text-base font-medium">
        {d.title ?? (d.kind === 'alert' ? 'Perhatian' : 'Konfirmasi')}
      </h2>
      {#if d.message}<p class="mt-1.5 text-sm leading-relaxed whitespace-pre-line text-ink-2">{d.message}</p>{/if}
      {#if d.kind === 'prompt'}
        <label class="label mt-3" for="dlg-input">{d.label}</label>
        <input
          id="dlg-input"
          class="input"
          bind:this={input}
          bind:value
          placeholder={d.placeholder ?? ''}
          autocomplete="off"
        />
        {#if error}<p class="mt-1.5 text-xs text-red-300" role="alert">{error}</p>{/if}
      {/if}
      <div class="mt-5 flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
        {#if d.kind !== 'alert'}<button type="button" onclick={cancel} class="btn btn-secondary">
            {d.cancelText}
          </button>{/if}
        <button
          data-ok
          class="btn {d.danger ? 'border border-red-400/40 bg-red-500/90 text-white hover:bg-red-500' : 'btn-primary'}"
        >
          {d.confirmText}
        </button>
      </div>
    </form>
  {/if}
</dialog>
