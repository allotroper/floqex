interface PaginationProps {
  currentPage: number
  totalPages: number
  totalCount?: number
  onPageChange: (page: number) => void
  variant?: 'fixed' | 'inline'
}

export default function Pagination({
  currentPage,
  totalPages,
  totalCount,
  onPageChange,
  variant = 'fixed',
}: PaginationProps) {
  const safeTotalPages = Math.max(1, totalPages)
  const safeCurrentPage = Math.min(Math.max(1, currentPage), safeTotalPages)

  const prevDisabled = safeCurrentPage <= 1
  const nextDisabled = safeCurrentPage >= safeTotalPages

  const rootClass = variant === 'inline' ? 'pagination pagination--in-card' : 'pagination'

  return (
    <div className={rootClass}>
      <button type="button" disabled={prevDisabled} onClick={() => onPageChange(Math.max(1, safeCurrentPage - 1))}>
        上一页
      </button>
      <span className="pagination-info">
        第 {safeCurrentPage} / {safeTotalPages} 页{typeof totalCount === 'number' ? `（共 ${totalCount} 条）` : ''}
      </span>
      <button type="button" disabled={nextDisabled} onClick={() => onPageChange(Math.min(safeTotalPages, safeCurrentPage + 1))}>
        下一页
      </button>
    </div>
  )
}
