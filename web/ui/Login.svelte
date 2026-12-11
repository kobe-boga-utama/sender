<script>
  import { api } from './api.js'
  import Icon from './Icon.svelte'
  import ThemeToggle from './ThemeToggle.svelte'

  let { onlogin } = $props()
  let username = $state('')
  let password = $state('')
  let error = $state('')
  let busy = $state(false)
  let showPass = $state(false)
  let capsLock = $state(false)
  let shake = $state(0)
  const features = [
    { icon: 'chat', title: 'WhatsApp', desc: 'Kirim pesan & lampiran lewat sesi WAHA' },
    { icon: 'mail', title: 'Email', desc: 'SMTP dengan template HTML & teks' },
    { icon: 'clock', title: 'Antrian & jadwal', desc: 'Retry otomatis dan pengiriman terjadwal' },
  ]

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
      shake++
    } finally {
      busy = false
    }
  }
</script>

<div class="grid min-h-screen lg:grid-cols-[1.1fr_1fr]">
  <!-- Panel brand (desktop) -->
  <aside class="brand-panel relative hidden overflow-hidden p-10 text-white lg:flex lg:flex-col">
    <div class="glow glow-a"></div>
    <div class="glow glow-b"></div>
    <div class="grid-bg"></div>

    <div class="relative flex items-center gap-2.5">
      <div class="grid size-9 place-items-center rounded-lg bg-white/15 ring-1 ring-white/25 backdrop-blur"><Icon name="send" size={18} /></div>
      <span class="text-lg font-semibold tracking-tight">Sender</span>
    </div>

    <div class="relative my-auto max-w-md">
      <h2 class="text-3xl leading-tight font-semibold tracking-tight xl:text-4xl">Satu tempat untuk semua broadcast Anda.</h2>
      <p class="mt-3 text-white/75">Kelola pesan WhatsApp dan Email, pantau status pengiriman, dan atur template tanpa berpindah aplikasi.</p>

      <ul class="mt-8 space-y-3">
        {#each features as f}
          <li class="flex items-start gap-3 rounded-xl bg-white/8 p-3 ring-1 ring-white/12 backdrop-blur-sm">
            <div class="grid size-9 shrink-0 place-items-center rounded-lg bg-white/15"><Icon name={f.icon} size={18} /></div>
            <div>
              <p class="text-sm font-medium">{f.title}</p>
              <p class="text-sm text-white/70">{f.desc}</p>
            </div>
          </li>
        {/each}
      </ul>
    </div>

    <p class="relative text-xs text-white/60">© {new Date().getFullYear()} Sender · Panel admin internal</p>
  </aside>

  <!-- Form -->
  <main class="relative flex items-center justify-center px-4 py-12 sm:px-8">
    <a href="#/" class="btn btn-ghost absolute top-4 left-4 px-2.5 py-1.5 text-sm text-ink-2"><Icon name="back" size={15} />Beranda</a>
    <div class="absolute top-4 right-4"><ThemeToggle /></div>

    <div class="w-full max-w-sm">
      <div class="mb-8">
        <div class="mb-5 grid size-11 place-items-center rounded-xl bg-brand text-brand-ink shadow-sm lg:hidden"><Icon name="send" size={22} /></div>
        <h1 class="text-2xl font-semibold tracking-tight">Selamat datang kembali</h1>
        <p class="mt-1.5 text-sm text-ink-2">Masuk dengan akun admin untuk melanjutkan.</p>
      </div>

      {#key shake}
        <form onsubmit={submit} class="space-y-5" class:shake={shake > 0}>
          <div>
            <label class="label" for="u">Username</label>
            <div class="field">
              <span class="field-icon"><Icon name="user" size={16} /></span>
              <input
                id="u"
                autofocus
                class="input field-input"
                bind:value={username}
                autocomplete="username"
                autocapitalize="off"
                spellcheck="false"
                placeholder="Masukkan username"
                aria-invalid={!!error}
                required
              />
            </div>
          </div>

          <div>
            <label class="label" for="p">Password</label>
            <div class="field">
              <span class="field-icon"><Icon name="lock" size={16} /></span>
              <input
                id="p"
                type={showPass ? 'text' : 'password'}
                class="input field-input pr-10"
                bind:value={password}
                onkeydown={checkCaps}
                onkeyup={checkCaps}
                onblur={() => (capsLock = false)}
                autocomplete="current-password"
                placeholder="Masukkan password"
                aria-invalid={!!error}
                required
              />
              <button
                type="button"
                class="absolute inset-y-0 right-0 grid w-10 cursor-pointer place-items-center text-ink-3 transition hover:text-ink focus-visible:text-ink focus-visible:outline-none"
                onclick={() => (showPass = !showPass)}
                aria-label={showPass ? 'Sembunyikan password' : 'Tampilkan password'}
                title={showPass ? 'Sembunyikan password' : 'Tampilkan password'}
              >
                <Icon name={showPass ? 'eyeoff' : 'eye'} size={16} />
              </button>
            </div>
            {#if capsLock}
              <p class="mt-1.5 flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"><Icon name="alert" size={13} /> Caps Lock aktif</p>
            {/if}
          </div>

          {#if error}
            <div role="alert" class="flex items-start gap-2 rounded-lg border border-red-500/25 bg-red-500/10 px-3 py-2.5 text-sm text-red-600 dark:text-red-400">
              <Icon name="alert" size={16} />
              <span>{error}</span>
            </div>
          {/if}

          <button disabled={busy} class="btn btn-primary w-full py-2.5 text-[0.9375rem]">
            {#if busy}
              <span class="size-4 animate-spin rounded-full border-2 border-current border-r-transparent"></span>
              Memeriksa…
            {:else}
              Masuk <Icon name="arrow" size={16} />
            {/if}
          </button>
        </form>
      {/key}

      <p class="mt-8 flex items-center justify-center gap-1.5 text-xs text-ink-3">
        <Icon name="shield" size={13} /> Sesi aman, berlaku 12 jam
      </p>
    </div>
  </main>
</div>

<style>
  .brand-panel {
    background: linear-gradient(145deg, #4338ca 0%, #4f46e5 45%, #7c3aed 100%);
  }
  :global(.dark) .brand-panel {
    background: linear-gradient(145deg, #1e1b4b 0%, #312e81 50%, #4c1d95 100%);
  }
  .glow {
    position: absolute;
    border-radius: 9999px;
    filter: blur(80px);
    opacity: 0.55;
    pointer-events: none;
  }
  .glow-a { width: 26rem; height: 26rem; top: -8rem; right: -6rem; background: #a78bfa; }
  .glow-b { width: 22rem; height: 22rem; bottom: -8rem; left: -6rem; background: #22d3ee; opacity: 0.35; }
  .grid-bg {
    position: absolute;
    inset: 0;
    background-image:
      linear-gradient(rgb(255 255 255 / 0.06) 1px, transparent 1px),
      linear-gradient(90deg, rgb(255 255 255 / 0.06) 1px, transparent 1px);
    background-size: 32px 32px;
    mask-image: radial-gradient(ellipse at center, black 30%, transparent 75%);
    pointer-events: none;
  }

  .field { position: relative; }
  .field-icon {
    position: absolute;
    inset-block: 0;
    left: 0;
    display: grid;
    place-items: center;
    width: 2.25rem;
    color: var(--ink-3);
    pointer-events: none;
    transition: color 0.15s;
  }
  .field:focus-within .field-icon { color: var(--brand); }
  .field-input {
    padding-left: 2.25rem;
    padding-block: 0.55rem;
  }

  .shake { animation: shake 0.4s ease-in-out; }
  @keyframes shake {
    0%, 100% { transform: translateX(0); }
    20%, 60% { transform: translateX(-6px); }
    40%, 80% { transform: translateX(6px); }
  }
  @media (prefers-reduced-motion: reduce) {
    .shake { animation: none; }
  }
</style>
