function isValidHttpLikeUrl(raw: string): boolean {
  const t = raw.trim()
  if (!t) return false
  try {
    const u = new URL(t)
    return u.protocol === 'http:' || u.protocol === 'https:'
  } catch {
    try {
      const u = new URL(`https://${t}`)
      return Boolean(u.hostname?.length)
    } catch {
      return false
    }
  }
}

export function validatePlateFieldValue(raw: string, typeHints: string[] | undefined): string | null {
  const hintsRaw = typeHints && typeHints.length > 0 ? typeHints : ['string']
  const hints = hintsRaw.map((h) => String(h).toLowerCase())
  const hasUrl = hints.includes('url')
  const hasString = hints.includes('string')
  const v = raw.trim()

  if (hasUrl) {
    if (!v) return '此项为必填'
    if (!isValidHttpLikeUrl(raw)) return '请输入有效的 URL（需为 http(s) 地址或合法主机名）'
    return null
  }

  if (hasString) {
    if (!v) return '此项为必填'
    return null
  }

  if (!v) return '此项为必填'
  return null
}

export function validateCredentialForm(
  form: Record<string, string>,
  fieldOrder: string[],
  plateTypes: Record<string, string[]>,
  options: {
    mode: 'create' | 'edit'
    credentialDirty: Set<string>
  },
): Record<string, string> {
  const errors: Record<string, string> = {}
  for (const field of fieldOrder) {
    if (field === 'secret_key' && options.mode === 'edit' && !options.credentialDirty.has('secret_key')) {
      continue
    }
    const raw = form[field] ?? ''
    const hints = plateTypes[field]
    const err = validatePlateFieldValue(raw, hints)
    if (err) errors[field] = err
  }
  return errors
}
