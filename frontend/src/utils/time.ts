export function formatTimeAgoLabel(iso?: string) {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const diffMs = Date.now() - d.getTime()
  if (diffMs < 0) return ''
  const sec = Math.floor(diffMs / 1000)
  if (sec < 60) return '刚刚'
  const min = Math.floor(sec / 60)
  if (min < 60) return `${min} 分钟`
  const hour = Math.floor(min / 60)
  if (hour < 24) return `${hour} 小时`
  const day = Math.floor(hour / 24)
  if (day < 30) return `${day} 天`
  const month = Math.floor(day / 30)
  if (month < 12) return `${month} 个月`
  const year = Math.floor(month / 12)
  return `${year} 年`
}
