<script>
  import WahaPanel from './WahaPanel.svelte'
  import EmailPanel from './EmailPanel.svelte'
  import QueuePanel from './QueuePanel.svelte'
</script>

<div class="mb-4 sm:mb-6">
  <h1 class="text-xl font-medium sm:text-2xl">Layanan</h1>
  <p class="mt-1 text-sm text-ink-3">
    Apakah setiap kanal tersambung, dan adakah pesan yang macet. Diperbarui tiap 10 detik.
  </p>
</div>

<!-- statistik selebar penuh, lalu satu grid card: tiap sesi WA + Email -->
<QueuePanel />
<div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
  <WahaPanel />
  <EmailPanel />
</div>
