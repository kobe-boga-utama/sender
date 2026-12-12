<script>
  import { api } from './api.js'
  import Icon from './Icon.svelte'

  let { onlogin } = $props()
  let username = $state('')
  let password = $state('')
  let error = $state('')
  let busy = $state(false)
  let showPass = $state(false)
  let capsLock = $state(false)

  function checkCaps(e) {
    capsLock = e.getModifierState?.('CapsLock') ?? false
  }

  async function submit(e) {
    e.preventDefault()
    if (busy) return
    busy = true
    error = ''
    try {
      const r = await api('/api/ui/login', { method: 'POST', body: { username: username.trim(), password } })
      onlogin(r.user)
    } catch (err) {
      error = err.message
      password = ''
    } finally {
      busy = false
    }
  }
</script>

<div class="flex min-h-dvh flex-col bg-canvas">
  <header class="flex h-14 items-center justify-between px-2 sm:px-4">
    <a href="#/" class="btn btn-ghost h-11 gap-2 px-3"><Icon name="back" size={15} />Beranda</a>
    <span class="flex items-center gap-2 pr-2 text-[15px] font-medium text-ink">
      <span class="text-brand"><Icon name="send" size={17} /></span>Sender
    </span>
  </header>

  <main class="flex flex-1 items-start justify-center px-4 pt-10 pb-16 sm:items-center sm:pt-0">
    <div class="w-full max-w-sm">
      <h1 class="text-2xl font-medium">Masuk ke Sender</h1>
      <p class="mt-1.5 text-sm text-ink-3">Gunakan akun admin yang diatur di ADMIN_USER dan ADMIN_PASS.</p>

      <form onsubmit={submit} class="mt-8 space-y-5">
        <div>
          <label class="label" for="u">Username</label>
          <input
            id="u"
            autofocus
            class="input py-2.5"
            bind:value={username}
            autocomplete="username"
            autocapitalize="off"
            spellcheck="false"
            aria-invalid={!!error}
            aria-describedby={error ? 'login-err' : undefined}
            required
          />
        </div>

        <div>
          <label class="label" for="p">Password</label>
          <div class="relative">
            <input
              id="p"
              type={showPass ? 'text' : 'password'}
              class="input py-2.5 pr-12"
              bind:value={password}
              onkeydown={checkCaps}
              onkeyup={checkCaps}
              onblur={() => (capsLock = false)}
              autocomplete="current-password"
              aria-invalid={!!error}
              aria-describedby={error ? 'login-err' : capsLock ? 'caps' : undefined}
              required
            />
            <button
              type="button"
              onclick={() => (showPass = !showPass)}
              class="absolute inset-y-0 right-0 grid w-11 place-items-center rounded-r-md text-ink-3 transition hover:text-ink"
              aria-label={showPass ? 'Sembunyikan password' : 'Tampilkan password'}
              aria-pressed={showPass}
            >
              <Icon name={showPass ? 'eyeoff' : 'eye'} size={16} />
            </button>
          </div>
          {#if capsLock}<p id="caps" class="mt-1.5 flex items-center gap-1.5 text-xs text-amber-300">
              <Icon name="alert" size={13} />Caps Lock aktif
            </p>{/if}
        </div>

        {#if error}
          <p
            id="login-err"
            role="alert"
            class="flex items-start gap-2 rounded-md border border-red-400/25 bg-red-400/10 px-3 py-2.5 text-sm text-red-300"
          >
            <Icon name="alert" size={16} /><span>{error}. Periksa username dan password, lalu coba lagi.</span>
          </p>
        {/if}

        <button disabled={busy} class="btn btn-primary min-h-11 w-full">
          {#if busy}<span
              class="size-4 animate-spin rounded-full border-2 border-current border-r-transparent"
              aria-hidden="true"
            ></span>Memeriksa…{:else}Masuk{/if}
        </button>
      </form>

      <p class="mt-8 flex items-center gap-1.5 text-xs text-ink-3">
        <Icon name="shield" size={13} />Sesi berlaku 12 jam, lalu Anda diminta masuk lagi.
      </p>
    </div>
  </main>
</div>
