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
import './styles/site.css'
import './styles/cv-list.css'
import './styles/editor.css'
import './styles/history.css'
import './styles/form.css'
import './styles/applications.css'
import './styles/share.css'
import './styles/public.css'
import './styles/translations.css'
import './styles/account.css'
import './styles/phone.css'
import App from './App.tsx'
import { I18nProvider } from './i18n/I18nProvider'
import { browserLang, initialLang, loadMessages } from './i18n/i18n'
import { DialogProvider } from './ui/Dialog'
import { ToastProvider } from './ui/Toast'
import { followBrowserScheme } from './ui/favicon'
import { applyTheme, storedTheme } from './ui/theme'
import { preventIosFocusZoom } from './ui/viewport'

applyTheme(storedTheme())
followBrowserScheme()
preventIosFocusZoom()

// The login page and shared CVs follow the browser (no account there); signed-in pages
// start in the last language used and switch to the account's once /me answers.
const path = window.location.pathname
const lang = path === '/login' || path.startsWith('/s/') ? browserLang() : initialLang()

// The catalogue loads before the first paint, so the page never flashes another language.
loadMessages(lang).then((t) =>
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <I18nProvider initial={{ lang, t }}>
        <ToastProvider>
          <DialogProvider>
            <App />
          </DialogProvider>
        </ToastProvider>
      </I18nProvider>
    </StrictMode>,
  ),
)
