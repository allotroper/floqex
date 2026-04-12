import { useState, useEffect } from 'react'
import { TOAST_EVENT } from '@/utils/toast'

const DISMISS_MS = 4500

interface Item {
  id: number
  text: string
}

let id = 0

export default function Toast() {
  const [items, setItems] = useState<Item[]>([])

  useEffect(() => {
    const handler = (e: Event) => {
      const message = (e as CustomEvent<string>).detail
      if (!message) return
      const item: Item = { id: ++id, text: message }
      setItems((prev) => [...prev, item])
      window.setTimeout(() => {
        setItems((prev) => prev.filter((i) => i.id !== item.id))
      }, DISMISS_MS)
    }
    window.addEventListener(TOAST_EVENT, handler)
    return () => window.removeEventListener(TOAST_EVENT, handler)
  }, [])

  if (items.length === 0) return null

  return (
    <div className="toast-container" role="alert" aria-live="assertive">
      {items.map((item) => (
        <div key={item.id} className="toast-item">
          {item.text}
        </div>
      ))}
    </div>
  )
}
