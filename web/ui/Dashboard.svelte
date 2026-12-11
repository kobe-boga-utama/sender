<script>
  import WahaPanel from './WahaPanel.svelte'
  import EmailPanel from './EmailPanel.svelte'
  import QueuePanel from './QueuePanel.svelte'
</script>

<div class="mb-3 flex flex-wrap items-baseline gap-x-3">
  <h1 class="text-xl font-semibold tracking-tight">Layanan</h1>
  <p class="text-xs text-ink-3">Status kanal, antrean, dan tes kirim · diperbarui otomatis</p>
</div>

<!-- statistik selebar penuh, lalu satu grid card: tiap sesi WA + Email -->
<QueuePanel />
<div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
  <WahaPanel />
  <EmailPanel />
</div>
