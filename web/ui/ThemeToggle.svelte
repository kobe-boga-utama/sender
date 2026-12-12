<script>
  import Icon from './Icon.svelte'
  import { getTheme, setTheme } from './theme.js'

  let theme = $state(getTheme())
  const OPTIONS = [
    ['light', 'sun', 'Terang'],
    ['dark', 'moon', 'Gelap'],
    ['system', 'monitor', 'Sistem'],
  ]
  function pick(t) {
    theme = t
    setTheme(t)
  }
</script>

<div class="inline-flex rounded-lg border border-line bg-surface-2 p-0.5" role="radiogroup" aria-label="Tema">
  {#each OPTIONS as [val, icon, label]}
    <button
      role="radio"
      aria-checked={theme === val}
      aria-label={label}
      title={label}
      onclick={() => pick(val)}
      class="grid size-7 cursor-pointer pointer-coarse:size-11 place-items-center rounded-md transition {theme === val ? 'bg-surface text-ink shadow-sm' : 'text-ink-3 hover:text-ink'}"
    ><Icon name={icon} size={15} /></button>
  {/each}
</div>
