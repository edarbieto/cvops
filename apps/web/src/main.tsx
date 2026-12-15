import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource/ibm-plex-sans/400.css'
import '@fontsource/ibm-plex-sans/500.css'
import '@fontsource/ibm-plex-sans/600.css'
import '@fontsource/jetbrains-mono/400.css'
import '@fontsource/jetbrains-mono/500.css'
import './styles/tokens.css'
import './styles/base.css'
import './styles/overlays.css'
import './styles/layout.css'
import './styles/login.css'
import './styles/cv-list.css'
import './styles/editor.css'
import './styles/history.css'
import './styles/form.css'
import './styles/applications.css'
import './styles/share.css'
import './styles/public.css'
import './styles/translations.css'
import './styles/account.css'
import App from './App.tsx'
import { DialogProvider } from './ui/Dialog'
import { ToastProvider } from './ui/Toast'
import { followBrowserScheme } from './ui/favicon'
import { applyTheme, storedTheme } from './ui/theme'

applyTheme(storedTheme())
followBrowserScheme()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ToastProvider>
      <DialogProvider>
        <App />
      </DialogProvider>
    </ToastProvider>
  </StrictMode>,
)
