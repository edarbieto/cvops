import {
  ArrowCounterClockwise,
  ArrowLeft,
  Check,
  ClockCounterClockwise,
  DotsThree,
  Eye,
  LinkSimple,
  PaintBrush,
  PencilSimple,
  Plus,
  Sparkle,
} from '@phosphor-icons/react'
import { useCallback, useEffect, useId, useRef, useState } from 'react'
import {
  ApiError,
  createVersion,
  formatContent,
  discardDraft,
  getCv,
  getDraft,
  deleteVersion,
  getVersion,
  overwriteVersion,
  startNewVersion,
  restoreVersion,
  saveDraft,
  updateCv,
  type Cv,
  type Draft,
  type Version,
} from './api'
import ExportMenu from './ExportMenu'
import HistoryPanel from './HistoryPanel'
import SharePanel from './SharePanel'
import { countProblems } from './editor/diagnostics'
import ProblemsList from './editor/ProblemsList'
import EditorTools from './editor/EditorTools'
import { parseCv, readText, setScalar } from './form/yamlEdit'
import ThemeDialog from './editor/ThemeDialog'
import { themeLabel } from './ui/themes'
import YamlEditor, { type EditorApi } from './editor/YamlEditor'
import FormView from './form/FormView'
import Paper from './preview/Paper'
import { usePreview } from './preview/usePreview'
import { navigate } from './router'
import TailorDialog from './TailorDialog'
import { useDialog } from './ui/dialogs'
import { useInstance } from './ui/instance'
import { COMPACT, useMedia } from './ui/media'
import Menu from './ui/Menu'
import Tabs from './ui/Tabs'
import { tabPanel } from './ui/tabPanel'
import PaneSwitch, { type Pane } from './editor/PaneSwitch'
import { editorTabs } from './editor/tabs'
import { errorText, useT } from './i18n/i18n'
import { useOnline } from './ui/online'
import { usePrefs } from './ui/prefs'
import { useToast } from './ui/toasts'

const AUTOSAVE_MS = 1000

type SaveState = 'saved' | 'pending' | 'saving' | 'conflict' | 'error' | 'offline'

/** The status dot's class for each save state. */
const STATUS_CLASS: Record<SaveState, string> = {
  saved: 'saved',
  pending: 'unsaved',
  saving: 'saving',
  conflict: 'conflict',
  error: 'failed',
  offline: 'unsaved',
}

const ms = (n: number) => `${Math.round(n)} ms`

export default function CvPage({ id }: { id: string }) {
  const t = useT()
  const toast = useToast()
  const dialog = useDialog()
  const [cv, setCv] = useState<Cv | null>(null)
  const [initial, setInitial] = useState<string | null>(null)
  const [docKey, setDocKey] = useState(0)
  // Bumped on every edit so the autosave timer restarts after the last keystroke.
  const [editTick, setEditTick] = useState(0)
  const [state, setState] = useState<SaveState>('saved')
  const online = useOnline()
  // Phones only: which half of the workspace is shown.
  const [pane, setPane] = useState<Pane>('edit')
  const [loadError, setLoadError] = useState<string | null>(null)
  const preview = usePreview()
  const { diagnostics, timings, show: showPreview, edit: editPreview } = preview
  // The version the draft is tied to (null: none yet), and whether saving makes a new version.
  const [base, setBase] = useState<{ version: number | null; newVersion: boolean; dirty: boolean }>({
    version: null,
    newVersion: true,
    dirty: true,
  })
  const [tab, setTab] = useState<'preview' | 'history' | 'share'>('preview')
  const { prefs } = usePrefs()
  const [leftTab, setLeftTab] = useState(prefs.editor_view)
  const tabsId = useId()
  const cvTitle = cv?.title
  useEffect(() => {
    if (cvTitle) document.title = `${cvTitle} · CVOps`
  }, [cvTitle])
  const [showProblems, setShowProblems] = useState(false)
  // Mirrors the editor so the form view re-renders on every change.
  const [content, setContent] = useState('')
  const editorApi = useRef<EditorApi | null>(null)
  const [historyKey, setHistoryKey] = useState(0)
  const [busy, setBusy] = useState(false)
  const [pickTheme, setPickTheme] = useState(false)
  const [tailoring, setTailoring] = useState(false)
  const instance = useInstance()
  // Rename and theme are buttons in the header while there is room, menu items otherwise.
  const compact = useMedia(COMPACT)

  const revision = useRef(0)
  const latest = useRef('')
  const savedContent = useRef('')
  const saveTimer = useRef<number | undefined>(undefined)

  /** Replaces the editor content with a draft from the server. */
  const applyDraft = useCallback(
    (d: Draft) => {
      // Shown as stored: the server formats content when it is saved, never the browser.
      const text = d.content
      revision.current = d.revision
      latest.current = text
      savedContent.current = text
      setInitial(text)
      setContent(text)
      setDocKey((k) => k + 1)
      setBase({ version: d.base_version, newVersion: d.new_version, dirty: d.dirty })
      setState('saved')
      showPreview(text)
    },
    [showPreview],
  )

  const load = useCallback(async () => {
    const c = await getCv(id)
    const d = await getDraft(c.id)
    setCv(c)
    applyDraft(d)
  }, [id, applyDraft])

  useEffect(() => {
    // Data fetch on mount: state is only set after the requests resolve.
    // oxlint-disable-next-line react/set-state-in-effect
    load().catch((e) => setLoadError(errorText(t, e)))
    // Loaded once per CV; the language only words the error.
  }, [load]) // eslint-disable-line react-hooks/exhaustive-deps

  const save = useCallback(
    async (text: string, ifRevision: number): Promise<boolean> => {
      if (!cv) return false
      setState('saving')
      try {
        const d = await saveDraft(cv.id, text, ifRevision)
        revision.current = d.revision
        savedContent.current = text
        setBase({ version: d.base_version, newVersion: d.new_version, dirty: d.dirty })
        setState(latest.current === text ? 'saved' : 'pending')
        return true
      } catch (err) {
        if (err instanceof ApiError && err.code === 'DRAFT_CONFLICT') {
          revision.current = Number(err.details.revision)
          setState('conflict')
        } else {
          // Offline the edits wait in the page; autosave resumes when the connection returns.
          setState(navigator.onLine ? 'error' : 'pending')
        }
        return false
      }
    },
    [cv],
  )

  // Debounced autosave, one request at a time; paused while a conflict is unresolved or
  // the browser is offline (it runs again on the `online` event).
  useEffect(() => {
    if (state !== 'pending' || !online) return
    saveTimer.current = window.setTimeout(() => save(latest.current, revision.current), AUTOSAVE_MS)
    return () => window.clearTimeout(saveTimer.current)
  }, [state, save, editTick, online])
  const shown: SaveState = !online && (state === 'pending' || state === 'error') ? 'offline' : state

  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (state !== 'saved') e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [state])

  /** Persists pending edits now; version actions always work on the saved draft. */
  async function flush(): Promise<boolean> {
    window.clearTimeout(saveTimer.current)
    if (state === 'conflict') return false
    if (latest.current === savedContent.current) return true
    return save(latest.current, revision.current)
  }

  /** Asks for the message and where to save. A draft tied to a version offers to save
   * over it (the default) or as a new version; a new version only asks for the message.
   * null when cancelled. */
  async function askSaveTarget(tied: Version | null): Promise<{ message: string; over: Version | null } | null> {
    if (!cv) return null
    const next = (cv.latest_version ?? 0) + 1
    if (!tied) {
      const message = await dialog.prompt({
        title: t.editor.saveNewTitle(next),
        label: t.editor.whatChanged,
        placeholder: t.editor.whatChangedPlaceholder,
        confirmLabel: t.editor.saveVersion,
        maxLength: 500,
      })
      return message ? { message, over: null } : null
    }
    const answer = await dialog.promptChoice({
      title: t.editor.saveTitle,
      choiceLabel: t.editor.saveAs,
      choices: [
        {
          value: 'over',
          label: t.editor.saveOver(tied.number),
          hint: t.editor.saveOverHint(tied.number, tied.locales.length > 1),
          text: tied.message,
        },
        { value: 'new', label: t.editor.saveAsNew(next) },
      ],
      label: t.editor.whatChanged,
      placeholder: t.editor.whatChangedPlaceholder,
      confirmLabel: t.editor.saveVersion,
      maxLength: 500,
    })
    if (!answer?.text) return null
    return { message: answer.text, over: answer.choice === 'over' ? tied : null }
  }

  async function onSaveVersion() {
    if (!cv) return
    let tied: Version | null = null
    if (base.version !== null && !base.newVersion) {
      try {
        tied = await getVersion(cv.id, base.version)
      } catch (err) {
        toast({ kind: 'error', title: errorText(t, err) })
        return
      }
    }
    const target = await askSaveTarget(tied)
    if (!target) return
    const { message: versionMessage, over } = target
    setBusy(true)
    try {
      if (!(await flush())) return
      const v = over
        ? await overwriteVersion(cv.id, over.number, versionMessage, revision.current)
        : await createVersion(cv.id, versionMessage, revision.current)
      if (v.revision !== revision.current) await adoptDraft()
      setBase({ version: v.number, newVersion: false, dirty: false })
      if (!over) setCv({ ...cv, latest_version: v.number })
      setHistoryKey((k) => k + 1)
      toast({ title: over ? t.editor.versionOverwritten(v.number) : t.editor.versionSaved(v.number), description: versionMessage })
    } catch (err) {
      // Only the layout changed: the server formatted the draft, which now matches its version.
      if (err instanceof ApiError && err.code === 'VERSION_NOTHING_TO_SAVE' && err.details.revision !== undefined)
        await adoptDraft().catch(() => {})
      const text = err instanceof ApiError && err.code === 'CV_INVALID' ? t.editor.fixBeforeVersion : errorText(t, err)
      toast({ kind: 'error', title: t.editor.versionNotSaved, description: text })
    } finally {
      setBusy(false)
    }
  }

  /** true when the draft was replaced. */
  async function replaceDraft(action: () => Promise<Draft>, done: string): Promise<boolean> {
    setBusy(true)
    try {
      if (!(await flush())) return false
      applyDraft(await action())
      setHistoryKey((k) => k + 1)
      toast({ title: done })
      return true
    } catch (err) {
      toast({ kind: 'error', title: errorText(t, err) })
      return false
    } finally {
      setBusy(false)
    }
  }

  /** Tailoring starts from a saved version and reads the saved draft: save typing first. */
  async function openTailoring() {
    if (!cv) return
    if (cv.latest_version === null) {
      toast({ kind: 'error', title: t.tailorFrom.needsVersion })
      return
    }
    if (!(await flush())) return
    setTailoring(true)
  }

  /** After a tailored version is saved, the draft holds it: show it and its history. */
  function closeTailoring(saved: boolean) {
    setTailoring(false)
    if (!saved) return
    load().catch((err) => toast({ kind: 'error', title: errorText(t, err) }))
    setHistoryKey((k) => k + 1)
  }

  async function onRestore(n: number) {
    if (!cv) return
    const ok = await dialog.confirm({
      title: t.editor.restoreTitle(n),
      body: t.editor.restoreBody,
      confirmLabel: t.editor.restoreConfirm(n),
    })
    if (!ok) return
    void replaceDraft(() => restoreVersion(cv.id, n, revision.current), t.editor.restored(n))
  }

  /** Puts the latest version on the workbench, to be saved as the next version. */
  async function onNewVersion() {
    if (!cv || cv.latest_version === null) return
    if (base.dirty) {
      const ok = await dialog.confirm({
        title: t.editor.newVersionTitle(cv.latest_version + 1),
        body: base.newVersion ? t.editor.newVersionBodyNew(cv.latest_version) : t.editor.newVersionBody(cv.latest_version, base.version ?? 0),
        confirmLabel: t.editor.newVersionConfirm,
      })
      if (!ok) return
    }
    void replaceDraft(() => startNewVersion(cv.id, revision.current), t.editor.newVersionStarted(cv.latest_version, cv.latest_version + 1))
  }

  async function onDeleteVersion(v: Version) {
    if (!cv) return
    const linked = (v.applications ?? 0) + (v.share_links ?? 0) > 0
    const ok = await dialog.confirm({
      title: t.editor.deleteVersionTitle(v.number),
      body: (
        <>
          <p>{t.editor.deleteVersionBody(v.number)}</p>
          {!!v.applications && <p>{t.editor.deleteVersionApplications(v.applications)}</p>}
          {!!v.share_links && <p>{t.editor.deleteVersionLinks(v.share_links)}</p>}
        </>
      ),
      confirmLabel: t.editor.deleteVersionConfirm(v.number),
      danger: true,
    })
    if (!ok) return
    setBusy(true)
    try {
      // Unlinks only what the dialog listed: a link made since is VERSION_IN_USE.
      await deleteVersion(cv.id, v.number, linked)
      const [c, d] = await Promise.all([getCv(cv.id), getDraft(cv.id)])
      setCv(c)
      setBase({ version: d.base_version, newVersion: d.new_version, dirty: d.dirty })
      toast({ title: t.editor.versionDeleted(v.number) })
    } catch (err) {
      toast({ kind: 'error', title: errorText(t, err) })
    } finally {
      setHistoryKey((k) => k + 1)
      setBusy(false)
    }
  }

  async function onDiscard() {
    if (!cv || base.version === null) return
    const ok = await dialog.confirm({
      title: t.common.discardChanges,
      body: t.editor.discardBody(base.version),
      confirmLabel: t.common.discard,
    })
    if (!ok) return
    void replaceDraft(() => discardDraft(cv.id, revision.current), t.editor.discarded(base.version))
  }

  const draftText = useCallback(() => latest.current, [])

  /** Rewrites the editor text in the canonical layout, as the server formats it (undoable).
   * Typing while the request runs wins: the answer is then dropped. */
  async function format() {
    const sent = latest.current
    try {
      const text = await formatContent(sent)
      if (text !== sent && latest.current === sent) editorApi.current?.replace(text)
    } catch (err) {
      toast({ kind: 'error', title: errorText(t, err) })
    }
  }

  /** Takes the saved draft's text into the editor after the server formatted it on a save:
   * an undoable edit that leaves the draft saved, or a reload without the editor. */
  async function adoptDraft() {
    if (!cv) return
    const d = await getDraft(cv.id)
    if (d.content !== latest.current && !editorApi.current) return applyDraft(d)
    revision.current = d.revision
    savedContent.current = d.content
    if (d.content !== latest.current) {
      latest.current = d.content
      editorApi.current?.replace(d.content)
    }
    setBase({ version: d.base_version, newVersion: d.new_version, dirty: d.dirty })
    setState('saved')
  }

  const onChange = useCallback(
    (text: string) => {
      latest.current = text
      setContent(text)
      setBase((b) => (b.dirty ? b : { ...b, dirty: true }))
      editPreview(text)
      setState((s) => (s === 'conflict' || s === 'saving' ? s : 'pending'))
      setEditTick((t) => t + 1)
    },
    [editPreview],
  )

  async function rename() {
    if (!cv) return
    const title = await dialog.prompt({
      title: t.common.renameCv,
      label: t.common.title,
      initial: cv.title,
      confirmLabel: t.common.rename,
      maxLength: 200,
    })
    if (title && title !== cv.title) setCv(await updateCv(cv.id, { title }))
  }

  if (loadError) return <p className="alert danger">{loadError}</p>
  if (!cv || initial === null) return null

  const problems = countProblems(t, diagnostics)
  // Edits not yet autosaved count as changes too.
  const cleanVersion = base.version !== null && !base.dirty && state === 'saved' ? base.version : null

  const doc = pickTheme ? parseCv(content) : null
  const currentTheme = (doc && readText(doc, ['design', 'theme'])) || 'classic'

  // A theme is one YAML value (design.theme): set it like any edit (undoable in the YAML tab).
  function applyTheme(theme: string | null) {
    setPickTheme(false)
    if (!theme) return
    const next = setScalar(latest.current, ['design', 'theme'], theme)
    if (next === latest.current) {
      toast({ kind: 'error', title: t.common.fixYamlFirst })
      return
    }
    editorApi.current?.replace(next)
    toast({ title: t.editor.themeChanged(themeLabel(theme)) })
  }

  return (
    <div className="cv-page">
      <div className="cv-head">
        <button type="button" className="ghost icon" aria-label={t.editor.back} title={t.editor.backTitle} onClick={() => navigate('/')}>
          <ArrowLeft size={16} />
        </button>
        <h1>{cv.title}</h1>
        {base.version === null ? (
          <span className="tag dashed lower">{t.editor.noVersionsTag}</span>
        ) : base.newVersion ? (
          <span className="tag dashed" title={t.editor.newVersionTagTitle(base.version, (cv.latest_version ?? 0) + 1)}>
            {t.editor.newVersionTag}
          </span>
        ) : base.dirty ? (
          <span className="tag dashed" title={t.editor.draftTitle(base.version)}>
            {t.editor.draftOf(base.version)}
          </span>
        ) : (
          <span className="tag" title={t.editor.matchesVersion}>
            V{base.version}
          </span>
        )}
        <span className={`status ${STATUS_CLASS[shown]}`}>{t.editor.status[shown]}</span>
        {/* Autosave runs on every pause in typing: screen readers hear only what needs the
            user, a conflict or a failed save. The region stays mounted so changes are read. */}
        <span className="sr-only" role="status">
          {state === 'conflict' ? t.editor.conflict : state === 'error' ? t.editor.status.error : ''}
        </span>
        <span className="spacer" />
        <PaneSwitch value={pane} onChange={setPane} inHead />
        {!compact && (
          <>
            <button type="button" onClick={() => void rename()}>
              {t.common.renameItem}
            </button>
            <button type="button" onClick={() => setPickTheme(true)}>
              {t.editor.themeItem}
            </button>
          </>
        )}
        {/* Without changes since the latest version the draft is that version: export it by number. */}
        <ExportMenu
          cvId={cv.id}
          locale={cv.primary_locale}
          version={cleanVersion ?? 'draft'}
          before={async () => problems.errors === 0 && (await flush())}
        />
        {!compact && (
          <button
            type="button"
            onClick={() => void onNewVersion()}
            disabled={busy || !online || cv.latest_version === null || (base.newVersion && !base.dirty)}
            title={t.editor.newVersionButtonTitle}
          >
            {t.editor.newVersion}
          </button>
        )}
        <button
          type="button"
          className="primary"
          onClick={() => void onSaveVersion()}
          disabled={busy || !online || !base.dirty || problems.errors > 0}
          title={
            !online ? t.editor.needsConnection
            : problems.errors > 0 ? t.common.fixYamlFirst
            : base.dirty ? undefined
            : t.editor.noChanges
          }
        >
          <Check size={16} />
          {t.editor.saveVersion}
        </button>
        <Menu
          className="icon"
          label={t.common.moreActions}
          trigger={<DotsThree size={16} weight="bold" />}
          items={[
            ...(compact
              ? [
                  { label: t.common.renameItem, icon: <PencilSimple size={16} />, onSelect: () => void rename() },
                  { label: t.editor.themeItem, icon: <PaintBrush size={16} />, onSelect: () => setPickTheme(true) },
                ]
              : []),
            ...(compact
              ? [
                  {
                    label: t.editor.newVersion,
                    icon: <Plus size={16} />,
                    disabled: busy || !online || cv.latest_version === null || (base.newVersion && !base.dirty),
                    onSelect: () => void onNewVersion(),
                  },
                ]
              : []),
            ...(instance?.ai?.enabled
              ? [{ label: t.tailorFrom.menuItem, icon: <Sparkle size={16} />, onSelect: () => void openTailoring() }]
              : []),
            {
              label: t.common.discardChangesItem,
              icon: <ArrowCounterClockwise size={16} />,
              disabled: busy || base.version === null || !base.dirty,
              onSelect: () => void onDiscard(),
            },
          ]}
        />
      </div>
      {pickTheme && <ThemeDialog current={currentTheme} onClose={applyTheme} />}
      {tailoring && <TailorDialog cv={cv} onClose={closeTailoring} />}
      {state === 'conflict' && (
        <div className="alert warning">
          {t.editor.conflict}{' '}
          <button type="button" onClick={() => load()}>
            {t.editor.loadTheirs}
          </button>{' '}
          <button type="button" onClick={() => save(latest.current, revision.current)}>
            {t.editor.keepMine}
          </button>
        </div>
      )}
      <PaneSwitch value={pane} onChange={setPane} />
      <div className="workspace" data-pane={pane}>
        <section className="pane">
          <Tabs idBase={tabsId} label={t.editor.tabsEditor} tabs={editorTabs(t)} value={leftTab} onChange={setLeftTab}>
            {leftTab === 'yaml' && <EditorTools onFormat={format} />}
          </Tabs>
          {/* The editor stays mounted: it owns the document and its undo history. */}
          <div className="editor-host" hidden={leftTab !== 'yaml'} {...tabPanel(tabsId, 'yaml')}>
            <YamlEditor
              key={docKey}
              initial={initial}
              onChange={onChange}
              diagnostics={diagnostics}
              label={t.editor.yamlLabel(cv.primary_locale)}
              onReady={(api) => (editorApi.current = api)}
            />
          </div>
          {leftTab === 'form' && (
            <div className="tab-panel" {...tabPanel(tabsId, 'form')}>
              <FormView text={content} onChange={(text) => editorApi.current?.replace(text)} diagnostics={diagnostics} />
            </div>
          )}
          {showProblems && diagnostics.length > 0 && (
            <div className="problems-panel" role="region" aria-label={t.editor.problems}>
              <ProblemsList
                diagnostics={diagnostics}
                onSelect={(d) => {
                  setLeftTab('yaml')
                  // The editor host is hidden while the form tab is shown; jump once it is visible.
                  requestAnimationFrame(() => editorApi.current?.goTo(d.line!, d.column))
                }}
              />
            </div>
          )}
          <footer className="pane-foot">
            {diagnostics.length > 0 ? (
              <button
                type="button"
                className={`problems-toggle ${problems.errors ? 'bad' : 'warn'}`}
                aria-expanded={showProblems}
                onClick={() => setShowProblems((v) => !v)}
              >
                <span aria-hidden>{showProblems ? '▾' : '▸'}</span> {problems.label}
                {problems.errors > 0 && t.editor.previewPaused}
              </button>
            ) : (
              <span className="muted">
                <b className="mono">{cv.primary_locale.toUpperCase()}</b> · YAML
              </span>
            )}
          </footer>
        </section>
        <section className="pane preview">
          <Tabs
            idBase={tabsId}
            label={t.editor.tabsOutput}
            tabs={[
              {
                id: 'preview',
                label: (
                  <>
                    <Eye size={16} />
                    {t.editor.tabPreview}
                  </>
                ),
              },
              {
                id: 'history',
                label: (
                  <>
                    <ClockCounterClockwise size={16} />
                    {t.editor.tabHistory}
                    {cv.latest_version ? <span className="count">{cv.latest_version}</span> : null}
                  </>
                ),
              },
              {
                id: 'share',
                label: (
                  <>
                    <LinkSimple size={16} />
                    {t.editor.tabShare}
                  </>
                ),
              },
            ]}
            value={tab}
            onChange={(t) => {
              setTab(t)
              if (t === 'history') setHistoryKey((k) => k + 1)
            }}
          />
          {tab === 'share' && (
            <div className="tab-panel" {...tabPanel(tabsId, 'share')}>
              <SharePanel cvId={cv.id} locales={cv.locales} />
            </div>
          )}
          {tab === 'history' && (
            <div className="tab-panel" {...tabPanel(tabsId, 'history')}>
              <HistoryPanel
                cvId={cv.id}
                locale={cv.primary_locale}
                draft={draftText}
                refreshKey={historyKey}
                draftSaved={state === 'saved'}
                working={base.newVersion ? null : base.version}
                onRestore={onRestore}
                onDelete={onDeleteVersion}
                onShowShares={() => setTab('share')}
              />
            </div>
          )}
          <div className="tab-panel" hidden={tab !== 'preview'} {...tabPanel(tabsId, 'preview')}>
            <Paper url={preview.url} pageRatio={preview.pageRatio} stale={preview.stale} alt={t.common.previewAlt} onLoad={preview.onLoad} />
            {preview.errors.length > 0 && <pre className="alert danger compile-errors">{preview.errors.join('\n')}</pre>}
          </div>
          <footer className="pane-foot muted" title={t.editor.timingsTitle}>
            {timings
              ? t.editor.timings(
                  ms(timings.last.total),
                  ms(timings.last.api),
                  ms(timings.last.fonts),
                  ms(timings.last.compile),
                  ms(timings.last.svg),
                  ms(timings.last.paint),
                  ms(timings.medianTotal),
                  timings.n,
                )
              : t.editor.timingsIdle}
          </footer>
        </section>
      </div>
    </div>
  )
}
