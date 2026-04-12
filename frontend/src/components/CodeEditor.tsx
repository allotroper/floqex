import { useRef, useCallback } from 'react'
import Editor, { type OnMount, type OnChange } from '@monaco-editor/react'
import type { editor } from 'monaco-editor'

interface CodeEditorProps {
  language: string
  value: string
  onChange: (value: string) => void
  height?: string | number
  readOnly?: boolean
}

const LANG_MAP: Record<string, string> = {
  python: 'python',
  py: 'python',
  javascript: 'javascript',
  js: 'javascript',
  node: 'javascript',
}

export default function CodeEditor({
  language,
  value,
  onChange,
  height = 320,
  readOnly = false,
}: CodeEditorProps) {
  const editorRef = useRef<editor.IStandaloneCodeEditor | null>(null)

  const handleMount: OnMount = useCallback((ed) => {
    editorRef.current = ed
    ed.focus()
  }, [])

  const handleChange: OnChange = useCallback(
    (val) => {
      onChange(val ?? '')
    },
    [onChange],
  )

  const monacoLang = LANG_MAP[language?.toLowerCase()] ?? 'python'

  return (
    <div className="code-editor-wrapper">
      <Editor
        height={height}
        language={monacoLang}
        value={value}
        onChange={handleChange}
        onMount={handleMount}
        theme="vs-dark"
        options={{
          readOnly,
          fontSize: 13,
          lineNumbers: 'on',
          minimap: { enabled: false },
          scrollBeyondLastLine: false,
          tabSize: 4,
          insertSpaces: true,
          automaticLayout: true,
          wordWrap: 'on',
          folding: true,
          bracketPairColorization: { enabled: true },
          padding: { top: 12, bottom: 12 },
          renderLineHighlight: 'line',
          smoothScrolling: true,
          cursorBlinking: 'smooth',
          cursorSmoothCaretAnimation: 'on',
          overviewRulerBorder: false,
          hideCursorInOverviewRuler: true,
          scrollbar: {
            verticalScrollbarSize: 8,
            horizontalScrollbarSize: 8,
          },
        }}
        loading={
          <div className="code-editor-loading">加载编辑器中...</div>
        }
      />
    </div>
  )
}
