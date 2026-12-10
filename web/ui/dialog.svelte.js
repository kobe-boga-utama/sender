// Modal dialog sebagai pengganti confirm()/prompt()/alert() bawaan browser.
// Pakai: if (await confirmDialog({ title, message, confirmText, danger })) ...
//        const v = await promptDialog({ title, label, value }) // null = batal
//        await alertDialog({ title, message })
// <Dialog /> dipasang sekali di App.svelte.
export const dlg = $state({ current: null })

function open(opts) {
  return new Promise((resolve) => {
    dlg.current?.resolve(dlg.current.kind === 'prompt' ? null : false) // dialog lama dibatalkan
    dlg.current = { ...opts, resolve }
  })
}

export const confirmDialog = (o) => open({ kind: 'confirm', confirmText: 'Lanjutkan', cancelText: 'Batal', ...o })
export const alertDialog = (o) => open({ kind: 'alert', confirmText: 'OK', ...o })
export const promptDialog = (o) => open({ kind: 'prompt', confirmText: 'Simpan', cancelText: 'Batal', value: '', ...o })
