<script>
  import { api } from './api.js'
  import Icon from './Icon.svelte'
  import Login from './Login.svelte'
  import Landing from './Landing.svelte'
  import List from './List.svelte'
  import Dashboard from './Dashboard.svelte'
  import ApiKeys from './ApiKeys.svelte'
  import TemplateList from './TemplateList.svelte'
  import TemplateEditor from './TemplateEditor.svelte'
  import Compose from './Compose.svelte'
  import Detail from './Detail.svelte'
  import Groups from './Groups.svelte'
  import Dialog from './Dialog.svelte'
  import Contacts from './Contacts.svelte'
  import Audit from './Audit.svelte'

  let user = $state(null)
  let ready = $state(false)
  let route = $state(parse())

  function parse() {
    const [h, qs = ''] = (location.hash.replace(/^#/, '') || '/').split('?')
    const [, a, b] = h.split('/')
    const p = new URLSearchParams(qs)
    if (a === 'new')
      return {
        page: 'new',
        tpl: p.get('tpl') ?? '',
        group: p.get('group') ?? '',
        session: p.get('session') ?? '',
        mention: p.get('mention') ?? '',
        ctag: p.get('ctag') ?? '',
        cmatch: p.get('cmatch') ?? '',
        cids: p.get('cids') ?? '',
      }
    if (a === 'contacts') return { page: 'contacts', tab: b === 'optouts' ? 'optouts' : 'contacts' }
    if (a === 'audit') return { page: 'audit' }
    if (a === 'groups') return { page: 'groups', session: p.get('session') ?? '' }
    if (a === 'templates')
      return b
        ? { page: 'template', id: b, starter: new URLSearchParams(qs).get('starter') ?? '' }
        : { page: 'templates' }
    if (a === 'm' && b) return { page: 'detail', id: b }
    if (a === 'history') return { page: 'list' }
    if (a === 'keys') return { page: 'keys' }
    if (a === 'login') return { page: 'login' }
    return { page: 'home' }
  }

  window.addEventListener('hashchange', () => {
    route = parse()
    sheet?.open && sheet.close()
    window.scrollTo(0, 0)
  })

  api('/api/ui/me')
    .then((u) => (user = u.user))
    .catch(() => {})
    .finally(() => (ready = true))

  async function logout() {
    await api('/api/ui/logout', { method: 'POST' })
    user = null
  }

  // Tujuan dikelompokkan menurut pekerjaan operator: mengirim, mengelola penerima, mengatur sistem.
  const GROUPS = [
    {
      label: 'Kirim',
      items: [
        { href: '#/', icon: 'monitor', label: 'Layanan', pages: ['home'] },
        { href: '#/history', icon: 'clock', label: 'Riwayat', pages: ['list', 'detail'] },
        { href: '#/templates', icon: 'file', label: 'Template', pages: ['templates', 'template'] },
      ],
    },
    {
      label: 'Penerima',
      items: [
        { href: '#/contacts', icon: 'users', label: 'Kontak', pages: ['contacts'] },
        { href: '#/groups', icon: 'chat', label: 'Grup WA', pages: ['groups'] },
      ],
    },
    {
      label: 'Sistem',
      items: [
        { href: '#/keys', icon: 'key', label: 'API Key', pages: ['keys'] },
        { href: '#/audit', icon: 'shield', label: 'Audit', pages: ['audit'] },
        { href: '/docs/', icon: 'braces', label: 'API Docs', pages: [], external: true },
      ],
    },
  ]
  const current = $derived(GROUPS.flatMap((g) => g.items).find((i) => i.pages.includes(route.page)))
  const pageTitle = $derived(route.page === 'new' ? 'Buat broadcast' : (current?.label ?? 'Sender'))

  // Rail ikon: default di layar < 1024px (tablet), pilihan pengguna diingat.
  const RAIL_KEY = 'sender-rail'
  let rail = $state(localStorage.getItem(RAIL_KEY) ? localStorage.getItem(RAIL_KEY) === '1' : innerWidth < 1024)
  function toggleRail() {
    rail = !rail
    localStorage.setItem(RAIL_KEY, rail ? '1' : '0')
  }

  // Sheet navigasi ponsel: <dialog> modal memberi Escape dan perangkap fokus; fokus kembali ke tombol Menu.
  let sheet = $state()
  let menuBtn = $state()
  const openSheet = () => sheet.showModal()
  const closeSheet = () => sheet.close()
</script>

{#snippet navList(compact)}
  {#each GROUPS as g, gi}
    <div class={gi ? 'mt-4' : ''}>
      {#if compact}
        {#if gi}<div class="mx-3 mb-3 border-t border-line" aria-hidden="true"></div>{/if}
      {:else}
        <p class="mb-1 px-3 text-xs text-ink-3">{g.label}</p>
      {/if}
      <ul class="space-y-px">
        {#each g.items as it}
          {@const on = current === it}
          <li>
            <a
              href={it.href}
              target={it.external ? '_blank' : undefined}
              rel={it.external ? 'noopener' : undefined}
              aria-current={on ? 'page' : undefined}
              aria-label={compact ? it.label + (it.external ? ' (tab baru)' : '') : undefined}
              title={compact ? it.label : undefined}
              class="relative flex min-h-10 items-center gap-3 rounded-md text-sm transition pointer-coarse:min-h-11 {compact
                ? 'justify-center'
                : 'px-3'} {on
                ? 'bg-surface-3 font-medium text-ink'
                : 'text-ink-2 hover:bg-surface-2 hover:text-ink active:bg-surface-3'}"
            >
              {#if on}<span class="absolute inset-y-2 left-0 w-0.5 rounded-full bg-brand" aria-hidden="true"
                ></span>{/if}
              <Icon name={it.icon} size={17} />
              {#if !compact}
                <span class="flex-1 truncate">{it.label}</span>
                {#if it.external}<span class="text-ink-3"><Icon name="external" size={13} /></span><span
                    class="sr-only"
                  >
                    (tab baru)
                  </span>{/if}
              {/if}
            </a>
          </li>
        {/each}
      </ul>
    </div>
  {/each}
{/snippet}

{#snippet account(compact)}
  <div class="flex items-center gap-2 {compact ? 'flex-col' : ''}">
    <span
      class="grid size-8 shrink-0 place-items-center rounded-full bg-surface-3 text-xs font-medium text-ink uppercase"
      title={user}
      aria-hidden={compact}
    >
      {user[0]}
    </span>
    {#if !compact}<span class="min-w-0 flex-1 truncate text-sm text-ink-2">{user}</span>{/if}
    <button onclick={logout} class="btn btn-ghost size-10 p-0" title="Keluar" aria-label="Keluar">
      <Icon name="logout" size={16} />
    </button>
  </div>
{/snippet}

{#if !ready}
  <div class="grid min-h-dvh place-items-center text-sm text-ink-3" role="status">Memuat sesi…</div>
{:else if !user}
  {#if route.page === 'home' && !location.hash.replace(/^#\/?/, '')}
    <Landing />
  {:else}
    <Login onlogin={() => (route.page === 'login' && history.replaceState(null, '', '#/'), location.reload())} />
  {/if}
{:else}
  <a
    href="#main"
    class="sr-only z-50 rounded-md bg-ink px-3 py-2 text-sm text-canvas focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:inline-flex focus:min-h-11 focus:items-center"
  >
    Lewati ke konten
  </a>

  <!-- Ponsel: bar atas ringkas (56px) dengan tombol Menu berlabel -->
  <header
    class="sticky top-0 z-30 flex h-14 items-center gap-2 border-b border-line bg-canvas/95 px-2 pt-[env(safe-area-inset-top)] md:hidden"
  >
    <button
      bind:this={menuBtn}
      onclick={openSheet}
      class="btn btn-ghost h-11 gap-2 px-3 text-ink"
      aria-haspopup="dialog"
      aria-controls="nav-sheet"
    >
      <Icon name="menu" size={18} />Menu
    </button>
    <span class="min-w-0 flex-1 truncate text-center text-sm font-medium text-ink">{pageTitle}</span>
    <a href="#/new" class="btn h-11 bg-ink px-3 text-canvas hover:bg-ink-2" aria-label="Buat broadcast">
      <Icon name="plus" size={16} />Buat
    </a>
  </header>

  <dialog
    id="nav-sheet"
    bind:this={sheet}
    aria-label="Menu navigasi"
    onclick={(e) => e.target === sheet && closeSheet()}
    onclose={() => menuBtn?.focus()}
    class="sheet m-0 h-dvh max-h-none w-[min(20rem,85vw)] max-w-none border-r border-line bg-surface p-0 text-ink-2 backdrop:bg-black/60"
  >
    <div class="flex h-full flex-col pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]">
      <div class="flex h-14 items-center justify-between border-b border-line pr-2 pl-4">
        <a href="#/" class="flex items-center gap-2 text-[15px] font-medium text-ink">
          <span class="text-brand"><Icon name="send" size={17} /></span>Sender
        </a>
        <button onclick={closeSheet} class="btn btn-ghost size-11 p-0" aria-label="Tutup menu">
          <Icon name="x" size={18} />
        </button>
      </div>
      <!-- klik pada tautan (termasuk Enter) menutup sheet, juga saat tautan halaman aktif diklik dan hash tidak berubah -->
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
      <nav
        class="flex-1 overflow-y-auto px-2 py-3"
        aria-label="Menu utama"
        onclick={(e) => e.target.closest('a') && closeSheet()}
      >
        {@render navList(false)}
      </nav>
      <div class="border-t border-line px-3 py-2">{@render account(false)}</div>
    </div>
  </dialog>

  <div class="md:flex" style="--sidebar-w: {rail ? '4rem' : '15rem'}">
    <!-- Tablet & desktop: sidebar tetap; rail ikon saat diciutkan -->
    <aside
      id="sidebar"
      class="sticky top-0 hidden h-dvh shrink-0 flex-col border-r border-line bg-surface transition-[width] duration-200 md:flex {rail
        ? 'w-16'
        : 'w-60'}"
    >
      <div class="flex h-14 items-center gap-2 {rail ? 'justify-center' : 'pr-2 pl-4'}">
        <a
          href="#/"
          class="flex min-h-10 items-center gap-2 text-[15px] font-medium text-ink"
          aria-label="Sender, beranda"
        >
          <span class="text-brand"><Icon name="send" size={17} /></span>{#if !rail}Sender{/if}
        </a>
      </div>
      <div class="px-2 pb-3 {rail ? 'flex justify-center' : ''}">
        <a
          href="#/new"
          class="btn bg-ink text-canvas hover:bg-ink-2 {rail ? 'size-10 p-0' : 'w-full'}"
          aria-label={rail ? 'Buat broadcast' : undefined}
          title={rail ? 'Buat broadcast' : undefined}
          aria-current={route.page === 'new' ? 'page' : undefined}
        >
          <Icon name="plus" size={16} />{#if !rail}Buat broadcast{/if}
        </a>
      </div>
      <nav class="flex-1 overflow-y-auto px-2" aria-label="Menu utama">{@render navList(rail)}</nav>
      <div class="space-y-1 border-t border-line px-2 py-2">
        <div class={rail ? '' : 'px-1'}>{@render account(rail)}</div>
        <button
          onclick={toggleRail}
          aria-expanded={!rail}
          aria-controls="sidebar"
          class="flex min-h-10 w-full items-center gap-3 rounded-md text-sm text-ink-3 transition hover:bg-surface-2 hover:text-ink {rail
            ? 'justify-center'
            : 'px-3'}"
          aria-label={rail ? 'Lebarkan sidebar' : 'Ciutkan sidebar'}
          title={rail ? 'Lebarkan sidebar' : undefined}
        >
          <Icon name="panel" size={17} />{#if !rail}<span>Ciutkan</span>{/if}
        </button>
      </div>
    </aside>

    <main id="main" tabindex="-1" class="min-w-0 flex-1 outline-none">
      <div
        class="mx-auto max-w-[1200px] px-4 pt-4 pb-[calc(1.5rem+env(safe-area-inset-bottom))] sm:px-6 sm:pt-6 lg:px-8 lg:pt-8"
      >
        {#if route.page === 'new'}
          {#key [route.tpl, route.group, route.session, route.mention, route.ctag, route.cmatch, route.cids].join('|')}<Compose
              tpl={route.tpl}
              group={route.group}
              session={route.session}
              mention={route.mention}
              ctag={route.ctag}
              cmatch={route.cmatch}
              cids={route.cids}
            />{/key}
        {:else if route.page === 'groups'}
          <Groups session={route.session} />
        {:else if route.page === 'templates'}
          <TemplateList />
        {:else if route.page === 'template'}
          {#key route.id + route.starter}<TemplateEditor id={route.id} starter={route.starter} />{/key}
        {:else if route.page === 'detail'}
          {#key route.id}<Detail id={route.id} />{/key}
        {:else if route.page === 'contacts'}
          {#key route.tab}<Contacts tab={route.tab} />{/key}
        {:else if route.page === 'audit'}
          <Audit />
        {:else if route.page === 'keys'}
          <ApiKeys />
        {:else if route.page === 'list'}
          <List />
        {:else}
          <Dashboard />
        {/if}
      </div>
    </main>
  </div>
{/if}

<Dialog />

<style>
  .sheet[open] {
    animation: sheet-in 180ms ease-out;
  }
  .sheet::backdrop {
    animation: fade-in 180ms ease-out;
  }
  @keyframes sheet-in {
    from {
      transform: translateX(-100%);
    }
  }
  @keyframes fade-in {
    from {
      opacity: 0;
    }
  }
</style>
