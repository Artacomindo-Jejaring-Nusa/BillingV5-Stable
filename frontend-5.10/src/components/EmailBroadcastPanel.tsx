import { useCallback, useEffect, useState } from 'react'
import { Loader2, Mail, Search, Send, Users } from 'lucide-react'
import apiClient from '@/services/api'
import artacomLogo from '@/assets/artacom-logo.png'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Textarea } from '@/components/ui/textarea'

export interface EmailTemplatePreset {
  key: string
  name: string
  subject: string
  title: string
  body: string
  cta_label: string
  cta_url: string
}

export interface SimplePelangganOption {
  id: number
  nama: string
  email?: string | null
}

const FALLBACK_TEMPLATES: EmailTemplatePreset[] = [
  {
    key: 'invoice_info',
    name: 'Pemberitahuan Tagihan / Invoice',
    subject: '[Artacom] Pemberitahuan Tagihan Layanan Internet',
    title: 'Pemberitahuan Tagihan Layanan Internet',
    body: 'Yth. Pelanggan Setia,\n\nTagihan layanan internet Anda untuk periode berjalan telah diterbitkan. Mohon segera melakukan pembayaran sebelum tanggal jatuh tempo agar layanan tetap aktif tanpa gangguan.\n\nAnda dapat melihat rincian tagihan dan melakukan pembayaran melalui aplikasi Portal Ajnusa.',
    cta_label: 'Buka Portal Pelanggan',
    cta_url: 'https://www.jelantik.com',
  },
  {
    key: 'policy_update',
    name: 'Update Regulasi & Kebijakan Privasi',
    subject: '[Artacom] Pembaruan Regulasi & Kebijakan Privasi Layanan',
    title: 'Pembaruan Syarat, Ketentuan & Kebijakan Privasi',
    body: 'Yth. Pelanggan Setia,\n\nKami informasikan terdapat pembaruan pada Syarat & Ketentuan serta Kebijakan Privasi layanan PT. Artacomindo Jejaring Nusa guna meningkatkan transparansi dan perlindungan data pelanggan.\n\nSilakan meninjau dokumen terbaru melalui tautan di bawah ini.',
    cta_label: 'Lihat Kebijakan Privasi',
    cta_url: 'https://jpo.jelantik.com/privacy-policy',
  },
  {
    key: 'mobile_update',
    name: 'Update Aplikasi Mobile (Android & iOS)',
    subject: '[Artacom] Pembaruan Aplikasi Portal Ajnusa Tersedia',
    title: 'Segera Update Aplikasi Portal Ajnusa',
    body: 'Yth. Pelanggan Setia,\n\nAplikasi Portal Ajnusa versi terbaru kini telah tersedia di Google Play Store dan Apple App Store dengan peningkatan performa, keamanan, serta kemudahan pengecekan tagihan dan Live Chat.\n\nSilakan perbarui aplikasi Anda sekarang untuk pengalaman terbaik.',
    cta_label: 'Kunjungi Website Resmi',
    cta_url: 'https://www.ajnusa.com',
  },
  {
    key: 'custom',
    name: 'Pengumuman Custom',
    subject: '[Artacom] Informasi Layanan',
    title: 'Informasi Layanan Pelanggan',
    body: 'Yth. Pelanggan Setia,\n\n',
    cta_label: '',
    cta_url: '',
  },
]

interface EmailBroadcastPanelProps {
  initialPelanggan?: SimplePelangganOption[]
  onSuccess?: (message: string) => void
  onError?: (message: string) => void
}

export function EmailBroadcastPanel({
  initialPelanggan = [],
  onSuccess,
  onError,
}: EmailBroadcastPanelProps) {
  const [templates, setTemplates] = useState<EmailTemplatePreset[]>(FALLBACK_TEMPLATES)
  const [selectedTemplateKey, setSelectedTemplateKey] = useState('invoice_info')

  const [recipientMode, setRecipientMode] = useState<'all' | 'selected' | 'custom'>(
    initialPelanggan.length > 0 ? 'selected' : 'all'
  )
  const [selectedCustomers, setSelectedCustomers] = useState<SimplePelangganOption[]>(initialPelanggan)
  const [customerSearch, setCustomerSearch] = useState('')
  const [customerOptions, setCustomerOptions] = useState<SimplePelangganOption[]>([])
  const [loadingCustomers, setLoadingCustomers] = useState(false)

  const [customEmailsText, setCustomEmailsText] = useState('')
  const [subject, setSubject] = useState(FALLBACK_TEMPLATES[0].subject)
  const [title, setTitle] = useState(FALLBACK_TEMPLATES[0].title)
  const [body, setBody] = useState(FALLBACK_TEMPLATES[0].body)
  const [ctaLabel, setCtaLabel] = useState(FALLBACK_TEMPLATES[0].cta_label)
  const [ctaURL, setCtaURL] = useState(FALLBACK_TEMPLATES[0].cta_url)
  const [sending, setSending] = useState(false)

  useEffect(() => {
    if (initialPelanggan.length > 0) {
      setRecipientMode('selected')
      setSelectedCustomers(initialPelanggan)
    }
  }, [initialPelanggan])

  useEffect(() => {
    const loadTemplates = async () => {
      try {
        const res = await apiClient.get('/system/email-templates', {
          headers: { 'X-Silent': 'true' },
        })
        if (Array.isArray(res.data?.data) && res.data.data.length > 0) {
          setTemplates(res.data.data)
        }
      } catch {
        // use fallback templates
      }
    }
    void loadTemplates()
  }, [])

  const searchCustomers = useCallback(async (q: string) => {
    setLoadingCustomers(true)
    try {
      const res = await apiClient.get('/pelanggan', {
        params: { page: 1, limit: 25, search: q.trim() || undefined },
        headers: { 'X-Silent': 'true' },
      })
      const items = Array.isArray(res.data?.data) ? res.data.data : []
      setCustomerOptions(
        items.filter((p: SimplePelangganOption) => p.email && p.email.trim() !== '')
      )
    } catch {
      setCustomerOptions([])
    } finally {
      setLoadingCustomers(false)
    }
  }, [])

  useEffect(() => {
    if (recipientMode !== 'selected') return
    const timer = setTimeout(() => {
      void searchCustomers(customerSearch)
    }, 300)
    return () => clearTimeout(timer)
  }, [recipientMode, customerSearch, searchCustomers])

  const applyTemplate = (key: string) => {
    setSelectedTemplateKey(key)
    const found = templates.find((t) => t.key === key)
    if (found) {
      setSubject(found.subject)
      setTitle(found.title)
      setBody(found.body)
      setCtaLabel(found.cta_label || '')
      setCtaURL(found.cta_url || '')
    }
  }

  const toggleCustomer = (cust: SimplePelangganOption) => {
    setSelectedCustomers((prev) =>
      prev.some((c) => c.id === cust.id) ? prev.filter((c) => c.id !== cust.id) : [...prev, cust]
    )
  }

  const handleSend = async () => {
    if (!subject.trim() || !title.trim() || !body.trim()) {
      onError?.('Subject, judul, dan isi pesan email wajib diisi.')
      return
    }

    const customEmails = customEmailsText
      .split(/[\n,;]+/)
      .map((s) => s.trim())
      .filter(Boolean)

    if (recipientMode === 'selected' && selectedCustomers.length === 0 && customEmails.length === 0) {
      onError?.('Pilih minimal satu pelanggan beremail atau isi email custom.')
      return
    }
    if (recipientMode === 'custom' && customEmails.length === 0) {
      onError?.('Masukkan minimal satu alamat email tujuan.')
      return
    }

    setSending(true)
    try {
      const res = await apiClient.post('/system/send-email', {
        recipient_mode: recipientMode,
        pelanggan_ids: recipientMode === 'selected' ? selectedCustomers.map((c) => c.id) : [],
        custom_emails: customEmails,
        subject: subject.trim(),
        title: title.trim(),
        body: body.trim(),
        cta_label: ctaLabel.trim(),
        cta_url: ctaURL.trim(),
      })
      onSuccess?.(res.data?.message || 'Email broadcast sedang dikirim!')
    } catch (err: unknown) {
      const msg =
        (err as { response?: { data?: { error?: string } } })?.response?.data?.error ||
        'Gagal mengirim email broadcast.'
      onError?.(msg)
    } finally {
      setSending(false)
    }
  }

  return (
    <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
      <Card className="lg:col-span-7 py-0 overflow-hidden">
        <CardHeader className="px-5 py-4">
          <div className="flex items-center justify-between gap-3">
            <div>
              <CardTitle className="text-base font-bold flex items-center gap-2">
                <Mail className="h-4 w-4 text-primary" />
                Kirim Email Pelanggan (no-reply@ajnusa.com)
              </CardTitle>
              <CardDescription className="text-xs mt-0.5">
                Kirim pemberitahuan invoice, regulasi/kebijakan privasi, atau update aplikasi mobile.
              </CardDescription>
            </div>
            <Badge variant="outline" className="text-xs">
              SMTP 465 SSL
            </Badge>
          </div>
        </CardHeader>
        <Separator />
        <CardContent className="p-5 space-y-4">
          {/* Recipient Mode */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div className="space-y-1.5">
              <Label className="text-sm font-medium">Target Penerima</Label>
              <Select
                value={recipientMode}
                onValueChange={(v) => setRecipientMode(v as 'all' | 'selected' | 'custom')}
              >
                <SelectTrigger className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">Semua Pelanggan Beremail (Select All)</SelectItem>
                  <SelectItem value="selected">Pilih Pelanggan Tertentu</SelectItem>
                  <SelectItem value="custom">Email Custom Manual</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1.5">
              <Label className="text-sm font-medium">Template Email</Label>
              <Select value={selectedTemplateKey} onValueChange={applyTemplate}>
                <SelectTrigger className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {templates.map((tpl) => (
                    <SelectItem key={tpl.key} value={tpl.key}>
                      {tpl.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          {/* Selected Customer Picker */}
          {recipientMode === 'selected' && (
            <div className="rounded-xl border bg-muted/30 p-3.5 space-y-2.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-semibold flex items-center gap-1.5">
                  <Users className="h-3.5 w-3.5" />
                  Pelanggan Terpilih ({selectedCustomers.length})
                </span>
                {selectedCustomers.length > 0 && (
                  <button
                    type="button"
                    onClick={() => setSelectedCustomers([])}
                    className="text-[11px] text-destructive hover:underline"
                  >
                    Kosongkan Pilihan
                  </button>
                )}
              </div>

              {selectedCustomers.length > 0 && (
                <div className="flex flex-wrap gap-1.5 max-h-24 overflow-y-auto">
                  {selectedCustomers.map((c) => (
                    <Badge
                      key={c.id}
                      variant="secondary"
                      className="text-[11px] cursor-pointer hover:bg-destructive/15"
                      onClick={() => toggleCustomer(c)}
                    >
                      {c.nama} {c.email ? `(${c.email})` : ''} ×
                    </Badge>
                  ))}
                </div>
              )}

              <div className="relative">
                <Search className="h-3.5 w-3.5 text-muted-foreground absolute left-3 top-1/2 -translate-y-1/2" />
                <Input
                  value={customerSearch}
                  onChange={(e) => setCustomerSearch(e.target.value)}
                  placeholder="Cari nama atau email pelanggan..."
                  className="h-8 pl-8 text-xs bg-background"
                />
              </div>

              <div className="max-h-36 overflow-y-auto divide-y rounded-lg border bg-background">
                {loadingCustomers ? (
                  <div className="p-3 text-center text-xs text-muted-foreground">Memuat pelanggan...</div>
                ) : customerOptions.length === 0 ? (
                  <div className="p-3 text-center text-xs text-muted-foreground">
                    Tidak ada pelanggan dengan email terdaftar.
                  </div>
                ) : (
                  customerOptions.map((c) => {
                    const checked = selectedCustomers.some((s) => s.id === c.id)
                    return (
                      <label
                        key={c.id}
                        className="flex items-center justify-between gap-2 px-3 py-1.5 text-xs hover:bg-muted/40 cursor-pointer"
                      >
                        <span className="truncate">
                          <span className="font-medium">{c.nama}</span>{' '}
                          <span className="text-muted-foreground">({c.email})</span>
                        </span>
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggleCustomer(c)}
                          className="accent-primary"
                        />
                      </label>
                    )
                  })
                )}
              </div>
            </div>
          )}

          {/* Custom / Extra Emails */}
          {(recipientMode === 'custom' || recipientMode === 'selected') && (
            <div className="space-y-1.5">
              <Label htmlFor="custom-emails" className="text-xs font-medium">
                {recipientMode === 'custom'
                  ? 'Alamat Email Tujuan (pisahkan dengan koma atau baris baru)'
                  : 'Tambahan Email Custom (opsional)'}
              </Label>
              <Textarea
                id="custom-emails"
                rows={2}
                value={customEmailsText}
                onChange={(e) => setCustomEmailsText(e.target.value)}
                placeholder="contoh: budi@gmail.com, ani@yahoo.com"
                className="text-xs"
              />
            </div>
          )}

          <div className="space-y-1.5">
            <Label htmlFor="email-subject" className="text-sm font-medium">
              Subject Email
            </Label>
            <Input
              id="email-subject"
              value={subject}
              onChange={(e) => setSubject(e.target.value)}
              placeholder="[Artacom] Judul Email"
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="email-title" className="text-sm font-medium">
              Judul di Dalam Email
            </Label>
            <Input
              id="email-title"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="Judul pengumuman"
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="email-body" className="text-sm font-medium">
              Isi Pesan
            </Label>
            <Textarea
              id="email-body"
              rows={5}
              value={body}
              onChange={(e) => setBody(e.target.value)}
              placeholder="Tulis pesan untuk pelanggan..."
            />
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div className="space-y-1.5">
              <Label htmlFor="cta-label" className="text-xs font-medium">
                Teks Tombol CTA (Opsional)
              </Label>
              <Input
                id="cta-label"
                value={ctaLabel}
                onChange={(e) => setCtaLabel(e.target.value)}
                placeholder="contoh: Buka Portal"
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="cta-url" className="text-xs font-medium">
                Link Tombol CTA (Opsional)
              </Label>
              <Input
                id="cta-url"
                value={ctaURL}
                onChange={(e) => setCtaURL(e.target.value)}
                placeholder="https://www.jelantik.com"
              />
            </div>
          </div>

          <div className="flex justify-end pt-2">
            <Button type="button" onClick={() => void handleSend()} disabled={sending}>
              {sending ? (
                <Loader2 className="h-4 w-4 mr-1.5 animate-spin" />
              ) : (
                <Send className="h-4 w-4 mr-1.5" />
              )}
              {sending ? 'Mengirim...' : 'Kirim Email Sekarang'}
            </Button>
          </div>
        </CardContent>
      </Card>

      {/* Live Branded Email Preview */}
      <Card className="lg:col-span-5 py-0 overflow-hidden">
        <CardHeader className="px-5 py-4">
          <CardTitle className="text-base font-bold">Pratinjau Email</CardTitle>
          <CardDescription className="text-xs mt-0.5">
            Dari: Portal Ajnusa &lt;no-reply@ajnusa.com&gt;
          </CardDescription>
        </CardHeader>
        <Separator />
        <CardContent className="p-4 bg-slate-100 dark:bg-slate-900/50">
          <div className="rounded-xl border bg-white text-slate-900 overflow-hidden shadow-xs">
            <div className="px-6 py-4 text-center border-b border-slate-100">
              <img src={artacomLogo} alt="Artacom" className="h-12 w-auto mx-auto object-contain" />
            </div>
            <div className="p-5 space-y-3">
              <h3 className="text-base font-bold text-[#0F2A8F]">{title || 'Judul Email'}</h3>
              <div className="text-xs leading-relaxed text-slate-600 whitespace-pre-line">
                {body || 'Isi pesan akan tampil di sini...'}
              </div>
              {ctaLabel.trim() && ctaURL.trim() && (
                <div className="pt-2 text-center">
                  <span className="inline-block px-5 py-2 rounded-lg text-xs font-semibold text-white bg-gradient-to-r from-[#0F2A8F] to-[#1E4FD8]">
                    {ctaLabel}
                  </span>
                </div>
              )}
            </div>
            <div className="px-5 py-3 bg-slate-50 border-t border-slate-200 text-center text-[10px] text-slate-500">
              <p>Email ini dikirim otomatis oleh sistem, mohon tidak membalas ke alamat ini.</p>
              <p className="mt-0.5">© PT. Artacomindo Jejaring Nusa • www.ajnusa.com • www.jelantik.com</p>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
