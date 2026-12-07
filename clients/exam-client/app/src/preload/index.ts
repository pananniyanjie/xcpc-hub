// Preload script exposing strictly typed exam client operations to Vue 3 Kiosk UI
const { contextBridge, ipcRenderer } = require('electron')

contextBridge.exposeInMainWorld('xcpcExamBridge', {
  getState: () => ipcRenderer.invoke('exam:get-state'),
  quitDemo: () => ipcRenderer.invoke('exam:quit-demo'),
  confirmQuit: () => ipcRenderer.invoke('exam:confirm-quit'),
  winMinimize: () => ipcRenderer.invoke('exam:win-minimize'),
  winToggleMaximize: () => ipcRenderer.invoke('exam:win-toggle-maximize'),
  setModalOpen: (open: boolean) => ipcRenderer.invoke('exam:set-modal-open', open),
  demoSetStage: (stage: string) => ipcRenderer.invoke('exam:demo-set-stage', stage),
  onRequestExitConfirm: (cb: () => void) => {
    ipcRenderer.on('exam:request-exit-confirm', () => cb())
  },
  onRequestLocalSettings: (cb: () => void) => {
    ipcRenderer.on('exam:request-local-settings', () => cb())
  },
  onFocusRegistration: (cb: () => void) => {
    ipcRenderer.on('exam:focus-registration', () => cb())
  },
  verifyAdminPin: (pin: string) => ipcRenderer.invoke('exam:verify-admin-pin', pin),
  advanceCheckin: (targetStage: string, verifyInputs?: Record<string, string>) =>
    ipcRenderer.invoke('exam:advance-checkin', targetStage, verifyInputs || {}),
  claimRegistrationSeat: (seatId: string) =>
    ipcRenderer.invoke('exam:claim-registration-seat', seatId),
  openContestBrowser: (url?: string) =>
    ipcRenderer.invoke('exam:open-contest-browser', url),
  dismissBroadcast: () =>
    ipcRenderer.invoke('exam:dismiss-broadcast'),
  ackProctorNotice: (id: number) =>
    ipcRenderer.invoke('exam:ack-proctor-notice', id),
  submitCodePrint: (payload: { filename: string; language: string; source_code: string }) =>
    ipcRenderer.invoke('exam:submit-print', payload),
  requestHelpdesk: (payload: { category: string; message: string }) =>
    ipcRenderer.invoke('exam:helpdesk', payload),
  getDeviceStatus: () => ipcRenderer.invoke('exam:device-status'),
  cancelHelpdesk: (ticketId: string) => ipcRenderer.invoke('exam:cancel-help', ticketId),
  refreshBootstrap: () => ipcRenderer.invoke('exam:refresh-bootstrap'),
  onNavigationBlocked: (cb: (info: unknown) => void) => {
    ipcRenderer.on('exam:navigation-blocked', (_ev: unknown, data: unknown) => cb(data))
  },
  onStateUpdated: (cb: (state: unknown) => void) => {
    ipcRenderer.on('exam:state-updated', (_ev: unknown, data: unknown) => cb(data))
  }
})
