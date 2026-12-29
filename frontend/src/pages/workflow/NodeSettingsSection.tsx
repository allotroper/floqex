import { useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { ChevronRight, Plus, type LucideIcon } from 'lucide-react'
import type { NodeFailure } from '../workflowFailures'

export default function NodeSettingsSection({
  title, icon: Icon, summary, alwaysOpen = false, issue, locating, invalidBody, bodyClassName, add, children,
}: {
  title: string
  icon: LucideIcon
  summary?: string
  alwaysOpen?: boolean
  issue?: NodeFailure
  locating?: boolean
  invalidBody?: boolean
  bodyClassName?: string
  add?: { label: string; run: () => void }
  children: ReactNode
}) {
  const id = useId()
  const body = useRef<HTMLDivElement>(null)
  const [expanded, setExpanded] = useState<boolean | undefined>(issue ? true : undefined)
  const open = alwaysOpen || expanded === true
  const collapsedSummary = open ? undefined : issue ? '需检查' : summary

  useLayoutEffect(() => {
    if (issue && !alwaysOpen) setExpanded(true)
  }, [issue, locating, alwaysOpen])

  useLayoutEffect(() => {
    if (!issue || !open || !body.current) return
    const section = body.current
    const target = invalidBody ? section : section.querySelector<HTMLElement>('[data-wf-invalid]') ?? section
    const height = section.closest('.wf-editor-scroll')?.clientHeight ?? 0
    target.scrollIntoView({ block: target.offsetHeight > height ? 'start' : 'center' })
  }, [issue, open, locating, invalidBody])

  return <section className="wf-editor-group">
    <div className="wf-editor-group-header">
      <h3>
        {alwaysOpen ? <span className="wf-editor-group-title"><Icon size={16} aria-hidden />{title}</span> : (
          <button type="button" className="wf-editor-group-toggle" aria-expanded={open} aria-controls={id}
            aria-describedby={collapsedSummary ? id + '-summary' : undefined} onClick={() => setExpanded(current => !current)}>
            <Icon size={16} aria-hidden />
            {title}
            {collapsedSummary && <span className="wf-editor-group-meta" id={id + '-summary'}
              title={collapsedSummary} aria-hidden data-warning={!!issue}>{collapsedSummary}</span>}
            <ChevronRight size={15} className="wf-editor-group-chevron" aria-hidden />
          </button>
        )}
      </h3>
      {add && <button type="button" className="wf-editor-add-btn" aria-label={add.label} title={add.label}
        onClick={() => {
          if (!alwaysOpen) setExpanded(true)
          add.run()
        }}>
        <Plus size={16} aria-hidden />
      </button>}
    </div>
    <div ref={body} id={id} hidden={!open} data-wf-invalid={invalidBody || undefined}
      className={bodyClassName ? 'wf-editor-section ' + bodyClassName : 'wf-editor-section'}>
      {(alwaysOpen || expanded !== undefined) && children}
    </div>
  </section>
}
