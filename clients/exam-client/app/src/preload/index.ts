// Preload script exposing strictly typed exam client operations to Vue 3 Kiosk UI
const { contextBridge, ipcRenderer } = require('electron')

contextBridge.exposeInMainWorld('xcpcExamBridge', {
  getState: () => ipcRenderer.invoke('exam:get-state'),
  advanceCheckin: (targetStage: string, verifyInputs?: Record<string, string>) =>
    ipcRenderer.invoke('exam:advance-checkin', targetStage, verifyInputs || {}),
  claimRegistrationSeat: (seatId: string) =>
    ipcRenderer.invoke('exam:claim-registration-seat', seatId),
  openContestBrowser: (url?: string) =>
    ipcRenderer.invoke('exam:open-contest-browser', url),
  dismissBroadcast: () =>
    ipcRenderer.invoke('exam:dismiss-broadcast'),
  submitCodePrint: (payload: { filename: string; language: string; source_code: string }) =>
    ipcRenderer.invoke('exam:submit-print', payload),
  requestHelpdesk: (payload: { category: string; message: string }) =>
    ipcRenderer.invoke('exam:helpdesk', payload),
  toggleSelfLearning: (superPassword: string) =>
    ipcRenderer.invoke('exam:toggle-learning', superPassword),
  refreshBootstrap: () => ipcRenderer.invoke('exam:refresh-bootstrap'),
  onStateUpdated: (cb: (state: unknown) => void) => {
    ipcRenderer.on('exam:state-updated', (_ev: unknown, data: unknown) => cb(data))
  }
})
