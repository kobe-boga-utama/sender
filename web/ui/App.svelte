<script>
  import { api } from './api.js'
  import Icon from './Icon.svelte'
  import ThemeToggle from './ThemeToggle.svelte'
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
    if (a === 'new') return { page: 'new', tpl: p.get('tpl') ?? '', group: p.get('group') ?? '', session: p.get('session') ?? '', mention: p.get('mention') ?? '', ctag: p.get('ctag') ?? '', cmatch: p.get('cmatch') ?? '', cids: p.get('cids') ?? '' }
    if (a === 'contacts') return { page: 'contacts', tab: b === 'optouts' ? 'optouts' : 'contacts' }
    if (a === 'audit') return { page: 'audit' }
    if (a === 'groups') return { page: 'groups', session: p.get('session') ?? '' }
    if (a === 'templates') return b ? { page: 'template', id: b, starter: new URLSearchParams(qs).get('starter') ?? '' } : { page: 'templates' }
    if (a === 'm' && b) return { page: 'detail', id: b }
    if (a === 'history') return { page: 'list' }
    if (a === 'keys') return { page: 'keys' }
    if (a === 'login') return { page: 'login' }
    return { page: 'home' }
  }

  window.addEventListener('hashchange', () => {
    route = parse()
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

  const nav = (active) =>
    `inline-flex pointer-coarse:min-h-11 shrink-0 items-center rounded-lg px-3 text-sm font-medium whitespace-nowrap transition xl:px-2.5 xl:py-1 ${active ? 'bg-surface-2 text-ink' : 'text-ink-2 hover:text-ink'}`
</script>

{#if !ready}
  <div class="grid min-h-screen place-items-center text-sm text-ink-3">Memuat…</div>
{:else if !user}
  {#if route.page === 'home' && !location.hash.replace(/^#\/?/, '')}
    <Landing />
  {:else}
    <Login onlogin={() => (route.page === 'login' && history.replaceState(null, '', '#/'), location.reload())} />
  {/if}
{:else}
  <header class="z-10 xl:sticky xl:top-0 border-b border-line bg-surface/80 backdrop-blur">
    <div class="mx-auto flex max-w-7xl flex-wrap items-center gap-x-4 gap-y-1 px-4 py-1.5">
      <a href="#/" class="mr-2 flex pointer-coarse:min-h-11 items-center gap-2.5" aria-label="Sender, beranda">
        <span class="grid size-7 place-items-center rounded-lg bg-brand text-brand-ink shadow-sm"><Icon name="send" size={16} /></span>
        <span class="text-[15px] font-semibold tracking-tight max-[26rem]:hidden">Sender</span>
      </a>
      <nav class="order-last -mx-1 flex w-full items-center gap-1 overflow-x-auto px-1 xl:order-none xl:mx-0 xl:w-auto xl:overflow-visible xl:px-0" aria-label="Menu utama">
        <a href="#/" class={nav(route.page === 'home')}>Layanan</a>
        <a href="#/history" class={nav(route.page === 'list' || route.page === 'detail')}>Riwayat</a>
        <a href="#/templates" class={nav(route.page === 'templates' || route.page === 'template')}>Template</a>
        <a href="#/contacts" class={nav(route.page === 'contacts')}>Kontak</a>
        <a href="#/groups" class={nav(route.page === 'groups')}>Grup WA</a>
        <a href="#/keys" class={nav(route.page === 'keys')}>API Key</a>
        <a href="#/audit" class={nav(route.page === 'audit')}>Audit</a>
        <a href="/docs/" target="_blank" rel="noopener" class={nav(false)}>API Docs</a>
      </nav>
      <div class="ml-auto flex items-center gap-2">
        <a href="#/new" class="btn btn-primary" aria-label="Buat broadcast"><Icon name="plus" size={15} /><span class="max-[26rem]:hidden">Buat broadcast</span></a>
        <ThemeToggle />
        <div class="flex items-center gap-2 sm:border-l sm:border-line sm:pl-3">
          <span class="hidden size-7 place-items-center rounded-full bg-brand-soft sm:grid text-xs font-semibold text-brand uppercase" title={user}>{user[0]}</span>
          <button onclick={logout} class="btn btn-ghost px-2 py-1.5" title="Keluar" aria-label="Keluar"><Icon name="logout" size={15} /></button>
        </div>
      </div>
    </div>
  </header>

  <main class="mx-auto max-w-7xl px-4 py-4">
    {#if route.page === 'new'}
      {#key [route.tpl, route.group, route.session, route.mention, route.ctag, route.cmatch, route.cids].join('|')}<Compose tpl={route.tpl} group={route.group} session={route.session} mention={route.mention} ctag={route.ctag} cmatch={route.cmatch} cids={route.cids} />{/key}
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
  </main>
{/if}

<Dialog />
