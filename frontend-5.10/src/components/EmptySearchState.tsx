import emptySearch3d from '@/assets/empty-search-3d.png'

interface EmptySearchStateProps {
  message: string
  className?: string
  imageClassName?: string
}

export function EmptySearchState({
  message,
  className = 'py-12 text-center text-sm text-muted-foreground space-y-3',
  imageClassName = 'h-32 w-auto object-contain mx-auto drop-shadow-md',
}: EmptySearchStateProps) {
  return (
    <div className={className}>
      <img src={emptySearch3d} alt="Data tidak ditemukan" className={imageClassName} />
      <p>{message}</p>
    </div>
  )
}
