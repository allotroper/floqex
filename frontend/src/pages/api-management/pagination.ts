export const agentsPerPage = 5

export function paginate<T>(items: T[], requestedPage: number, pageSize: number) {
  const pages = Math.max(1, Math.ceil(items.length / pageSize))
  const page = Math.min(pages, Math.max(1, requestedPage))
  const start = (page - 1) * pageSize
  return { items: items.slice(start, start + pageSize), page, pages }
}
