import { useId, type ReactNode } from 'react'
import { ChevronRight, type LucideIcon } from 'lucide-react'

export default function Section({ title, icon: Icon, summary, warning, open, toggle, keepMounted, children }: {
  title: string; icon: LucideIcon; summary?: string; warning?: boolean
  keepMounted?: boolean; open: boolean; toggle: () => void; children: ReactNode
}) {
  const id = useId()
  return <section className="he-group">
    <h3>
      <button type="button" aria-expanded={open} aria-controls={id}
        aria-describedby={!open && summary ? id + '-summary' : undefined} onClick={toggle}>
        <Icon size={16} aria-hidden />
        {title}
        <small id={id + '-summary'} aria-hidden title={summary} data-warning={warning}>{!open && summary}</small>
        <ChevronRight size={15} aria-hidden />
      </button>
    </h3>
    <div id={id} hidden={!open} className="he-group-body">{(open || keepMounted) && children}</div>
  </section>
}
