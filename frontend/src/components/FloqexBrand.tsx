type Props = {
  className?: string
  markClassName?: string
  wordClassName?: string
  /** 同一页面多处品牌 SVG 时需不同 id，避免渐变引用冲突 */
  gradientId?: string
}

export default function FloqexBrand({
  className,
  markClassName,
  wordClassName,
  gradientId = 'floqexBrandG',
}: Props) {
  const gid = gradientId
  const gradUrl = `url(#${gid})`

  return (
    <span className={className}>
      <svg
        className={markClassName}
        xmlns="http://www.w3.org/2000/svg"
        width="32"
        height="26"
        viewBox="0 0 32 26"
        fill="none"
        aria-hidden
      >
        <defs>
          <linearGradient id={gid} x1="0%" y1="100%" x2="100%" y2="0%">
            <stop offset="0%" stopColor="#A855F7" />
            <stop offset="100%" stopColor="#EC4899" />
          </linearGradient>
        </defs>

        <path
          d="M5 20
              C8 22, 11 20, 13.5 14.6
              C15.5 11.6, 18 9.5, 20.5 7.5
              C22.5 6, 24.5 5.8, 26.5 6.5"
          stroke={gradUrl}
          strokeWidth="2.6"
          strokeLinecap="round"
          fill="none"
        />

        <path
          d="M13.5 14.6
              C16 13.3, 18.5 13.1, 22 13.4"
          stroke={gradUrl}
          strokeWidth="2.2"
          strokeLinecap="round"
          fill="none"
        />

        <circle cx="5" cy="20" r="2.2" fill={gradUrl} />
        <circle cx="13.5" cy="14.6" r="2.2" fill={gradUrl} />
        <circle cx="26.5" cy="6.5" r="2.2" fill={gradUrl} />
        <circle cx="22" cy="13.4" r="2.2" fill={gradUrl} />
      </svg>
      <span className={wordClassName}>Floqex</span>
    </span>
  )
}
