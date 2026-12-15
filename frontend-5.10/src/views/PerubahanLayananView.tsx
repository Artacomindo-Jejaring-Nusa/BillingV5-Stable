import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  ArrowDownRight,
  ArrowUpRight,
  CalendarClock,
  Check,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  Trash2,
  X,
} from 'lucide-react'
import apiClient from '@/services/api'
import { EmptySearchState } from '@/components/EmptySearchState'
import { useAuthStore } from '@/stores/auth'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import type { HargaLayanan, PaketLayanan } from './HargaLayananView'
import type { LanggananItem } from './LanggananView'

interface PelangganOption {
  id: number
  nama: string
  no_telp?: string
  alamat?: string
  id_brand?: string | null
  brand_default?: string | null
  layanan?: string | null
}

export interface PerubahanLayananItem {
  id: number
  langganan_id: number
  pelanggan_id: number
  paket_lama_id: number
  paket_baru_id: number
  jenis: 'upgrade' | 'downgrade'
  tgl_efektif: string
  tgl_kembali: string | null
  status: 'pending' | 'diterapkan' | 'selesai' | 'dibatalkan'
  catatan: string | null
  created_by: string | null
  applied_at: string | null
  created_at: string | null
  paket_lama?: PaketLayanan
  paket_baru?: PaketLayanan
  pelanggan?: { id: number; nama: string; no_telp?: string }
}

const STATUS_LABEL: Record<PerubahanLayananItem['status'], string> = {
  pending: 'Menunggu',
  diterapkan: 'Diterapkan',
  selesai: 'Selesai',
  dibatalkan: 'Dibatalkan',
}

function formatTanggal(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleDateString('id-ID', { day: '2-digit', month: 'short', year: 'numeric' })
}

function formatCurrency(value?: number) {
  if (value === undefined || value === null) return '-'
  return new Intl.NumberFormat('id-ID', { style: 'currency', currency: 'IDR', minimumFractionDigits: 0 }).format(value)
}

interface FormState {
  langganan_id: string
  paket_baru_id: string
  tgl_efektif: string
  tgl_kembali: string
  catatan: string
}

const emptyForm = (): FormState => ({
  langganan_id: '',
  paket_baru_id: '',
  tgl_efektif: new Date().toISOString().slice(0, 10),
  tgl_kembali: '',
  catatan: '',
})

export function PerubahanLayananView() {
  const hasPermission = useAuthStore((s) => s.hasPermission)
  const canEdit = hasPermission('edit_langganan')

  const [list, setList] = useState<PerubahanLayananItem[]>([])
  const [loading, setLoading] = useState(true)
  const [statusFilter, setStatusFilter] = useState('Semua')
  const [searchQuery, setSearchQuery] = useState('')
  const [feedback, setFeedback] = useState<{ type: 'success' | 'error'; text: string } | null>(null)
  const [busyId, setBusyId] = useState<number | null>(null)

  const [formOpen, setFormOpen] = useState(false)
  const [form, setForm] = useState<FormState>(emptyForm())
  const [formError, setFormError] = useState('')
  const [saving, setSaving] = useState(false)
  const [paketList, setPaketList] = useState<PaketLayanan[]>([])
  const [brandList, setBrandList] = useState<HargaLayanan[]>([])
  const [pelangganList, setPelangganList] = useState<PelangganOption[]>([])
  const [selectedPelangganId, setSelectedPelangganId] = useState('')
  const [selectedLangganan, setSelectedLangganan] = useState<LanggananItem | null>(null)
  const [loadingPelangganDetail, setLoadingPelangganDetail] = useState(false)
  const [pelangganSearch, setPelangganSearch] = useState('')

  const [deleteTarget, setDeleteTarget] = useState<PerubahanLayananItem | null>(null)
  const [applyTarget, setApplyTarget] = useState<PerubahanLayananItem | null>(null)

  const fetchList = useCallback(async () => {
    setLoading(true)
    try {
      const params = new URLSearchParams({ page: '1', page_size: '100' })
      if (statusFilter !== 'Semua') params.set('status', statusFilter)
      if (searchQuery.trim()) params.set('search', searchQuery.trim())
      const res = await apiClient.get(`/perubahan_layanan?${params.toString()}`)
      const raw = res.data?.data ?? res.data
      setList(Array.isArray(raw) ? raw : [])
    } catch {
      setFeedback({ type: 'error', text: 'Gagal memuat daftar perubahan layanan.' })
    } finally {
      setLoading(false)
    }
  }, [statusFilter, searchQuery])

  useEffect(() => {
    void fetchList()
  }, [fetchList])

  const resolveBrand = useCallback(
    (rawBrand?: string | null): HargaLayanan | undefined => {
      const key = (rawBrand ?? '').trim().toLowerCase()
      if (!key) return undefined
      return brandList.find(
        (b) => b.id_brand.trim().toLowerCase() === key || b.brand.trim().toLowerCase() === key,
      )
    },
    [brandList],
  )

  const openCreate = async () => {
    setForm(emptyForm())
    setFormError('')
    setPelangganSearch('')
    setSelectedPelangganId('')
    setSelectedLangganan(null)
    setFormOpen(true)
    try {
      const [pRes, bRes, pelRes] = await Promise.allSettled([
        apiClient.get<PaketLayanan[]>('/paket_layanan'),
        apiClient.get<HargaLayanan[]>('/harga_layanan'),
        apiClient.get('/pelanggan?for_selection=true'),
      ])
      if (pRes.status === 'fulfilled') setPaketList(pRes.value.data ?? [])
      if (bRes.status === 'fulfilled') setBrandList(bRes.value.data ?? [])
      if (pelRes.status === 'fulfilled') {
        const raw = pelRes.value.data?.data ?? pelRes.value.data
        setPelangganList(Array.isArray(raw) ? raw : [])
      }
    } catch {
      setFormError('Gagal memuat data pelanggan atau paket.')
    }
  }

  const selectedPelanggan = useMemo(
    () => pelangganList.find((p) => String(p.id) === selectedPelangganId) ?? null,
    [pelangganList, selectedPelangganId],
  )

  const filteredPelanggan = useMemo(() => {
    const q = pelangganSearch.toLowerCase().trim()
    const matched = !q
      ? pelangganList
      : pelangganList.filter(
          (p) =>
            (p.nama ?? '').toLowerCase().includes(q) ||
            (p.no_telp ?? '').toLowerCase().includes(q) ||
            (p.alamat ?? '').toLowerCase().includes(q) ||
            String(p.id).includes(q),
        )
    return matched.slice(0, 100)
  }, [pelangganList, pelangganSearch])

  const handlePelangganSelect = async (pelangganIdStr: string) => {
    setSelectedPelangganId(pelangganIdStr)
    setSelectedLangganan(null)
    setForm((prev) => ({ ...prev, langganan_id: '', paket_baru_id: '' }))
    setFormError('')
    const pel = pelangganList.find((p) => String(p.id) === pelangganIdStr)
    if (!pel) return

    setLoadingPelangganDetail(true)
    try {
      const res = await apiClient.get(`/langganan?search=${encodeURIComponent(pel.nama)}&limit=100`)
      const raw = res.data?.data ?? res.data
      let items: LanggananItem[] = Array.isArray(raw) ? raw : []
      let owned = items.filter((l) => String(l.pelanggan_id) === String(pel.id))
      if (owned.length === 0) {
        const detailRes = await apiClient.get(`/pelanggan/${pel.id}`)
        const detail = detailRes.data?.data ?? detailRes.data
        if (Array.isArray(detail?.langganan)) {
          owned = detail.langganan
        }
      }
      const chosen =
        owned.find((l) => l.status !== 'Berhenti') ?? owned[0] ?? null
      setSelectedLangganan(chosen)
      if (chosen) {
        setForm((prev) => ({ ...prev, langganan_id: String(chosen.id) }))
      }
    } catch {
      setSelectedLangganan(null)
    } finally {
      setLoadingPelangganDetail(false)
    }
  }

  const customerBrand = useMemo(() => {
    const raw =
      selectedPelanggan?.id_brand ||
      selectedPelanggan?.brand_default ||
      selectedLangganan?.id_brand ||
      selectedLangganan?.brand
    return resolveBrand(raw) ?? (raw ? { id_brand: raw, brand: raw, pajak: 0, xendit_key_name: '' } : undefined)
  }, [selectedPelanggan, selectedLangganan, resolveBrand])

  const availablePaketList = useMemo(() => {
    return paketList.filter((p) => {
      if (String(p.id) === String(selectedLangganan?.paket_layanan_id ?? '')) return false
      if (!customerBrand) return true
      const pkgBrand = p.id_brand?.trim().toLowerCase()
      return (
        pkgBrand === customerBrand.id_brand.trim().toLowerCase() ||
        pkgBrand === customerBrand.brand.trim().toLowerCase()
      )
    })
  }, [paketList, selectedLangganan, customerBrand])

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setFormError('')
    if (!form.langganan_id) return setFormError('Pilih langganan terlebih dahulu.')
    if (!form.paket_baru_id) return setFormError('Pilih paket baru.')
    if (form.tgl_kembali && form.tgl_kembali < form.tgl_efektif) {
      return setFormError('Tanggal kembali tidak boleh sebelum tanggal efektif.')
    }

    setSaving(true)
    try {
      const res = await apiClient.post('/perubahan_layanan', {
        langganan_id: Number(form.langganan_id),
        paket_baru_id: Number(form.paket_baru_id),
        tgl_efektif: form.tgl_efektif,
        tgl_kembali: form.tgl_kembali || null,
        catatan: form.catatan || null,
      })
      setFormOpen(false)
      setFeedback({
        type: 'success',
        text:
          res.data?.status === 'pending'
            ? 'Perubahan layanan dijadwalkan.'
            : 'Perubahan layanan berhasil diterapkan.',
      })
      await fetchList()
      window.dispatchEvent(new Event('refresh-perubahan-count'))
    } catch (err) {
      const message =
        (err as { response?: { data?: { error?: string } } })?.response?.data?.error ||
        'Gagal menyimpan perubahan layanan.'
      setFormError(message)
    } finally {
      setSaving(false)
    }
  }

  const confirmApply = async () => {
    if (!applyTarget) return
    setBusyId(applyTarget.id)
    try {
      await apiClient.post(`/perubahan_layanan/${applyTarget.id}/apply`)
      setFeedback({ type: 'success', text: 'Perubahan layanan diterapkan ke langganan.' })
      setApplyTarget(null)
      await fetchList()
      window.dispatchEvent(new Event('refresh-perubahan-count'))
    } catch (err) {
      const message =
        (err as { response?: { data?: { error?: string } } })?.response?.data?.error ||
        'Gagal menerapkan perubahan.'
      setFeedback({ type: 'error', text: message })
    } finally {
      setBusyId(null)
    }
  }

  const cancelItem = async (item: PerubahanLayananItem) => {
    setBusyId(item.id)
    try {
      await apiClient.post(`/perubahan_layanan/${item.id}/cancel`)
      setFeedback({ type: 'success', text: 'Perubahan layanan dibatalkan.' })
      await fetchList()
      window.dispatchEvent(new Event('refresh-perubahan-count'))
    } catch {
      setFeedback({ type: 'error', text: 'Gagal membatalkan perubahan.' })
    } finally {
      setBusyId(null)
    }
  }

  const confirmDelete = async () => {
    if (!deleteTarget) return
    try {
      await apiClient.delete(`/perubahan_layanan/${deleteTarget.id}`)
      setFeedback({ type: 'success', text: 'Perubahan layanan dihapus.' })
      setDeleteTarget(null)
      await fetchList()
      window.dispatchEvent(new Event('refresh-perubahan-count'))
    } catch (err) {
      const message =
        (err as { response?: { data?: { error?: string } } })?.response?.data?.error ||
        'Gagal menghapus perubahan.'
      setFeedback({ type: 'error', text: message })
      setDeleteTarget(null)
    }
  }

  const pendingCount = list.filter((i) => i.status === 'pending').length

  return (
    <div className="p-4 md:p-6 space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h2 className="text-2xl font-bold tracking-tight">Perubahan Layanan</h2>
          <p className="text-sm text-muted-foreground">
            Catat permintaan upgrade/downgrade paket, termasuk perubahan sementara
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Badge variant="secondary" className="gap-1">
            <CalendarClock className="h-3.5 w-3.5" />
            {pendingCount} Menunggu
          </Badge>
          {canEdit && (
            <Button size="sm" onClick={() => void openCreate()}>
              <Plus className="mr-1.5 h-4 w-4" />
              Tambah Perubahan
            </Button>
          )}
        </div>
      </div>

      {feedback && (
        <div
          className={`flex items-center justify-between rounded-md border px-4 py-2.5 text-sm ${
            feedback.type === 'success'
              ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
              : 'border-destructive/40 bg-destructive/10 text-destructive'
          }`}
        >
          <span>{feedback.text}</span>
          <button type="button" onClick={() => setFeedback(null)} aria-label="Tutup">
            <X className="h-4 w-4" />
          </button>
        </div>
      )}

      <Card>
        <CardContent className="pt-5">
          <div className="flex flex-col sm:flex-row gap-3">
            <div className="relative flex-1">
              <Search className="h-4 w-4 text-muted-foreground absolute left-3 top-1/2 -translate-y-1/2" />
              <Input
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="Cari nama pelanggan atau nomor telepon..."
                className="pl-9"
              />
            </div>
            <Select value={statusFilter} onValueChange={setStatusFilter}>
              <SelectTrigger className="w-full sm:w-44">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="Semua">Semua Status</SelectItem>
                <SelectItem value="pending">Menunggu</SelectItem>
                <SelectItem value="diterapkan">Diterapkan</SelectItem>
                <SelectItem value="selesai">Selesai</SelectItem>
                <SelectItem value="dibatalkan">Dibatalkan</SelectItem>
              </SelectContent>
            </Select>
            <Button variant="outline" onClick={() => void fetchList()} disabled={loading}>
              <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
            </Button>
          </div>
        </CardContent>
      </Card>

      <Card className="overflow-hidden">
        <CardContent className="p-0">
          {loading ? (
            <div className="p-4 space-y-2">
              {Array.from({ length: 5 }).map((_, i) => (
                <Skeleton key={i} className="h-10 w-full" />
              ))}
            </div>
          ) : list.length === 0 ? (
            <EmptySearchState message="Belum ada perubahan layanan yang sesuai." />
          ) : (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader className="bg-muted/40">
                  <TableRow>
                    <TableHead className="px-4 py-3 text-xs uppercase tracking-wide">Pelanggan</TableHead>
                    <TableHead className="px-4 py-3 text-xs uppercase tracking-wide">Perubahan Paket</TableHead>
                    <TableHead className="px-4 py-3 text-xs uppercase tracking-wide">Efektif</TableHead>
                    <TableHead className="px-4 py-3 text-xs uppercase tracking-wide">Kembali</TableHead>
                    <TableHead className="px-4 py-3 text-xs uppercase tracking-wide">Status</TableHead>
                    <TableHead className="px-4 py-3 text-xs uppercase tracking-wide text-right">Aksi</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {list.map((item) => (
                    <TableRow key={item.id}>
                      <TableCell className="px-4 py-3.5">
                        <div className="font-medium">{item.pelanggan?.nama ?? `Pelanggan #${item.pelanggan_id}`}</div>
                        <div className="text-xs text-muted-foreground">{item.pelanggan?.no_telp ?? '-'}</div>
                      </TableCell>
                      <TableCell className="px-4 py-3.5">
                        <div className="flex items-center gap-1.5 text-sm">
                          <span className="text-muted-foreground">{item.paket_lama?.nama_paket ?? '-'}</span>
                          <span aria-hidden className="text-muted-foreground">→</span>
                          <span className="font-medium">{item.paket_baru?.nama_paket ?? '-'}</span>
                        </div>
                        <div className="mt-1 flex items-center gap-2">
                          <Badge
                            variant="outline"
                            className={
                              item.jenis === 'upgrade'
                                ? 'gap-1 text-emerald-600 border-emerald-500/40'
                                : 'gap-1 text-amber-600 border-amber-500/40'
                            }
                          >
                            {item.jenis === 'upgrade' ? (
                              <ArrowUpRight className="h-3 w-3" />
                            ) : (
                              <ArrowDownRight className="h-3 w-3" />
                            )}
                            {item.jenis === 'upgrade' ? 'Upgrade' : 'Downgrade'}
                          </Badge>
                          <span className="text-xs text-muted-foreground">
                            {formatCurrency(item.paket_baru?.harga)}
                          </span>
                        </div>
                        {item.catatan && (
                          <div className="mt-1 text-xs text-muted-foreground line-clamp-2">{item.catatan}</div>
                        )}
                      </TableCell>
                      <TableCell className="px-4 py-3.5 text-sm">{formatTanggal(item.tgl_efektif)}</TableCell>
                      <TableCell className="px-4 py-3.5 text-sm">
                        {item.tgl_kembali ? formatTanggal(item.tgl_kembali) : <span className="text-muted-foreground">Permanen</span>}
                      </TableCell>
                      <TableCell className="px-4 py-3.5">
                        <Badge
                          variant={item.status === 'pending' ? 'secondary' : 'outline'}
                          className={
                            item.status === 'diterapkan'
                              ? 'text-blue-600 border-blue-500/40'
                              : item.status === 'selesai'
                                ? 'text-emerald-600 border-emerald-500/40'
                                : item.status === 'dibatalkan'
                                  ? 'text-muted-foreground'
                                  : ''
                          }
                        >
                          {STATUS_LABEL[item.status]}
                        </Badge>
                      </TableCell>
                      <TableCell className="px-4 py-3.5 text-right whitespace-nowrap">
                        {canEdit && item.status === 'pending' && (
                          <>
                            <Button
                              size="icon"
                              variant="ghost"
                              className="text-emerald-600"
                              onClick={() => setApplyTarget(item)}
                              disabled={busyId === item.id}
                              title="Terapkan sekarang"
                            >
                              {busyId === item.id ? (
                                <Loader2 className="h-4 w-4 animate-spin" />
                              ) : (
                                <Check className="h-4 w-4" />
                              )}
                            </Button>
                            <Button
                              size="icon"
                              variant="ghost"
                              className="text-amber-600"
                              onClick={() => void cancelItem(item)}
                              disabled={busyId === item.id}
                              title="Batalkan"
                            >
                              <X className="h-4 w-4" />
                            </Button>
                          </>
                        )}
                        {canEdit && item.status !== 'diterapkan' && (
                          <Button
                            size="icon"
                            variant="ghost"
                            className="text-destructive hover:text-destructive"
                            onClick={() => setDeleteTarget(item)}
                            title="Hapus"
                          >
                            <Trash2 className="h-4 w-4" />
                          </Button>
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Form Dialog */}
      <Dialog open={formOpen} onOpenChange={setFormOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>Catat Perubahan Layanan</DialogTitle>
            <DialogDescription>
              Isi tanggal efektif hari ini bila perubahan langsung dijalankan, atau tanggal mendatang untuk dijadwalkan.
            </DialogDescription>
          </DialogHeader>
          <form onSubmit={submit} className="space-y-4">
            {formError && (
              <div className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                {formError}
              </div>
            )}
            <div className="space-y-1.5">
              <Label>
                Pelanggan (Data Pelanggan) <span className="text-destructive">*</span>
              </Label>
              <Input
                value={pelangganSearch}
                onChange={(e) => setPelangganSearch(e.target.value)}
                placeholder="Cari nama / no. telp / alamat pelanggan..."
                className="mb-2"
              />
              <Select
                value={selectedPelangganId}
                onValueChange={(v) => void handlePelangganSelect(v)}
              >
                <SelectTrigger className="w-full">
                  <SelectValue placeholder="Pilih pelanggan" />
                </SelectTrigger>
                <SelectContent>
                  {filteredPelanggan.length === 0 ? (
                    <div className="px-3 py-2 text-xs text-muted-foreground">Tidak ada pelanggan cocok</div>
                  ) : (
                    filteredPelanggan.map((p) => {
                      const b = resolveBrand(p.id_brand || p.brand_default)
                      return (
                        <SelectItem key={p.id} value={String(p.id)}>
                          {p.nama}
                          {b ? ` — ${b.brand}` : p.id_brand ? ` — ${p.id_brand}` : ''}
                          {p.no_telp ? ` (${p.no_telp})` : ''}
                        </SelectItem>
                      )
                    })
                  )}
                </SelectContent>
              </Select>
              {loadingPelangganDetail && (
                <p className="text-xs text-muted-foreground flex items-center gap-1.5">
                  <Loader2 className="h-3 w-3 animate-spin" /> Memeriksa langganan pelanggan...
                </p>
              )}
              {!loadingPelangganDetail && selectedPelanggan && selectedLangganan && (
                <p className="text-xs text-muted-foreground">
                  Brand: <span className="font-medium text-foreground">{customerBrand?.brand ?? '-'}</span> · Paket saat ini:{' '}
                  {selectedLangganan.nama_paket ?? '-'} ({selectedLangganan.status}) · Jatuh tempo{' '}
                  {formatTanggal(selectedLangganan.tgl_jatuh_tempo_pembayaran ?? selectedLangganan.tgl_jatuh_tempo)}
                </p>
              )}
              {!loadingPelangganDetail && selectedPelanggan && !selectedLangganan && (
                <p className="text-xs text-destructive">
                  Pelanggan ini belum memiliki data langganan. Buat langganan terlebih dahulu sebelum mencatat perubahan layanan.
                </p>
              )}
            </div>
            <div className="space-y-1.5">
              <Label>
                Paket Baru {customerBrand ? `(${customerBrand.brand})` : ''} <span className="text-destructive">*</span>
              </Label>
              <Select
                value={form.paket_baru_id}
                onValueChange={(v) => setForm({ ...form, paket_baru_id: v })}
                disabled={!selectedLangganan}
              >
                <SelectTrigger className="w-full">
                  <SelectValue placeholder={selectedPelanggan ? 'Pilih paket baru' : 'Pilih pelanggan terlebih dahulu'} />
                </SelectTrigger>
                <SelectContent>
                  {availablePaketList.length === 0 ? (
                    <div className="px-3 py-2 text-xs text-muted-foreground">
                      Tidak ada paket lain untuk brand ini
                    </div>
                  ) : (
                    availablePaketList.map((p) => {
                      const pb = resolveBrand(p.id_brand)
                      return (
                        <SelectItem key={p.id} value={String(p.id)}>
                          {pb ? `[${pb.brand}] ` : ''}
                          {p.nama_paket} · {p.kecepatan} Mbps · {formatCurrency(p.harga)}
                        </SelectItem>
                      )
                    })
                  )}
                </SelectContent>
              </Select>
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div className="space-y-1.5">
                <Label htmlFor="tgl_efektif">Tanggal Efektif</Label>
                <Input
                  id="tgl_efektif"
                  type="date"
                  value={form.tgl_efektif}
                  onChange={(e) => setForm({ ...form, tgl_efektif: e.target.value })}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="tgl_kembali">Kembali ke Paket Semula</Label>
                <Input
                  id="tgl_kembali"
                  type="date"
                  min={form.tgl_efektif || undefined}
                  value={form.tgl_kembali}
                  onChange={(e) => setForm({ ...form, tgl_kembali: e.target.value })}
                />
                <p className="text-xs text-muted-foreground">Kosongkan bila permanen.</p>
              </div>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="catatan">Catatan</Label>
              <textarea
                id="catatan"
                value={form.catatan}
                onChange={(e) => setForm({ ...form, catatan: e.target.value })}
                rows={3}
                placeholder="contoh: pelanggan sudah bayar tanggal 7, minta downgrade"
                className="flex w-full rounded-md border border-input bg-background px-3 py-2 text-sm ring-offset-background placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setFormOpen(false)}>
                Batal
              </Button>
              <Button type="submit" disabled={saving}>
                {saving && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                {saving ? 'Menyimpan...' : 'Simpan'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Apply Confirm */}
      <AlertDialog open={!!applyTarget} onOpenChange={(o) => !o && setApplyTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Terapkan Perubahan Sekarang</AlertDialogTitle>
            <AlertDialogDescription>
              Paket langganan {applyTarget?.pelanggan?.nama ?? ''} akan langsung diubah ke{' '}
              {applyTarget?.paket_baru?.nama_paket ?? 'paket baru'}. Lanjutkan?
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Batal</AlertDialogCancel>
            <AlertDialogAction onClick={() => void confirmApply()} disabled={busyId !== null}>
              {busyId !== null && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
              Terapkan
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Delete Confirm */}
      <AlertDialog open={!!deleteTarget} onOpenChange={(o) => !o && setDeleteTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Hapus Perubahan Layanan</AlertDialogTitle>
            <AlertDialogDescription>
              Yakin ingin menghapus catatan perubahan untuk {deleteTarget?.pelanggan?.nama ?? 'pelanggan ini'}?
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Batal</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => void confirmDelete()}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            >
              Hapus
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
