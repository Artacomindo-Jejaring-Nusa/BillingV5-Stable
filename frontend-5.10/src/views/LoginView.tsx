import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import type { AxiosError } from 'axios'
import {
  Activity,
  AlertCircle,
  CheckCircle2,
  ChevronLeft,
  Eye,
  EyeOff,
  KeyRound,
  Lock,
  Mail,
  Receipt,
  RefreshCw,
  ShieldCheck,
} from 'lucide-react'
import apiClient from '@/services/api'
import { useAuthStore } from '@/stores/auth'
import { useSettingsStore } from '@/stores/settings'
import { getDefaultHomeRoute } from '@/router/guards'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import loginIllustration from '@/assets/login-illustration.png'
import underMaintenance3d from '@/assets/under-maintenance-3d.png'

interface ErrorResponse {
  detail?: string
  message?: string
}

export function LoginView() {
  const navigate = useNavigate()
  const login = useAuthStore((s) => s.login)

  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [rememberMe, setRememberMe] = useState(false)
  const [showPassword, setShowPassword] = useState(false)

  const [showForgotPassword, setShowForgotPassword] = useState(false)
  const [resetEmail, setResetEmail] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [resetToken, setResetToken] = useState('')

  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [successMessage, setSuccessMessage] = useState('')
  const [bypassMaintenance, setBypassMaintenance] = useState(false)

  const maintenanceMode = useSettingsStore((s) => s.maintenanceMode)
  const maintenanceLoading = useSettingsStore((s) => s.isLoading)
  const fetchMaintenanceStatus = useSettingsStore((s) => s.fetchMaintenanceStatus)

  useEffect(() => {
    void fetchMaintenanceStatus()
    const rememberedEmail = localStorage.getItem('remember_email')
    if (rememberedEmail) {
      setEmail(rememberedEmail)
      setRememberMe(true)
    }
  }, [fetchMaintenanceStatus])

  const showMaintenanceModal = maintenanceMode.isActive && !bypassMaintenance

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!email.trim() || !password) {
      setError('Email dan kata sandi harus diisi')
      return
    }
    setError('')
    setLoading(true)
    try {
      const success = await login(email.trim(), password)
      if (success) {
        if (rememberMe) {
          localStorage.setItem('remember_email', email.trim())
        } else {
          localStorage.removeItem('remember_email')
        }
        const target = getDefaultHomeRoute(useAuthStore.getState().hasPermission) || '/dashboard'
        navigate(target)
      } else {
        setError('Email atau kata sandi salah')
      }
    } catch (err) {
      const axErr = err as AxiosError<ErrorResponse>
      setError(
        axErr.response?.data?.detail ||
          axErr.response?.data?.message ||
          'Terjadi kesalahan saat login'
      )
    } finally {
      setLoading(false)
    }
  }

  const handleResetPassword = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!resetEmail.trim() || !newPassword || !resetToken.trim()) {
      setError('Email, kata sandi baru, dan token harus diisi')
      return
    }
    setError('')
    setSuccessMessage('')
    setLoading(true)
    try {
      const response = await apiClient.post<{ message: string }>('/users/reset-password', {
        email: resetEmail.trim(),
        new_password: newPassword,
        token: resetToken.trim(),
      })
      setSuccessMessage(response.data.message || 'Kata sandi berhasil diatur ulang.')
      setShowForgotPassword(false)
    } catch (err) {
      const axErr = err as AxiosError<ErrorResponse>
      setError(
        axErr.response?.data?.detail ||
          axErr.response?.data?.message ||
          'Terjadi kesalahan saat mengatur ulang kata sandi'
      )
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="relative min-h-screen">
      <div
        className={`min-h-screen flex flex-col lg:flex-row bg-white text-[#0F172A] transition-all duration-300 ${
          showMaintenanceModal ? 'blur-md pointer-events-none select-none' : ''
        }`}
      >
      {/* Left Panel: Login Form */}
      <div className="w-full lg:w-1/2 min-h-screen flex flex-col justify-between px-6 py-8 sm:px-12 bg-white">
        <div className="flex-1 flex items-center justify-center">
          <div className="w-full max-w-[400px] space-y-8">
            {/* Brand */}
            <div className="flex items-center justify-center">
              <img
                src="/icon_dark.ico"
                alt="Jelantik Logo"
                className="h-24 w-auto object-contain"
                onError={(e) => {
                  ;(e.currentTarget as HTMLImageElement).src = '/Jelantik 1.svg'
                }}
              />
            </div>

            {!showForgotPassword ? (
              <div className="space-y-6">
                <div className="space-y-2">
                  <h1 className="text-[28px] font-bold leading-9 text-[#0F172A]">
                    Selamat Datang Kembali
                  </h1>
                  <p className="text-sm text-[#64748B]">
                    Silakan login untuk mengakses portal Anda
                  </p>
                </div>

                {error && (
                  <div className="flex items-center gap-2.5 rounded-xl border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-sm text-rose-700">
                    <AlertCircle className="h-4 w-4 shrink-0" />
                    <span>{error}</span>
                  </div>
                )}

                {successMessage && (
                  <div className="flex items-center gap-2.5 rounded-xl border border-emerald-200 bg-emerald-50 px-3.5 py-2.5 text-sm text-emerald-700">
                    <CheckCircle2 className="h-4 w-4 shrink-0" />
                    <span>{successMessage}</span>
                  </div>
                )}

                <form onSubmit={handleLogin} className="space-y-5">
                  <div className="space-y-2">
                    <Label htmlFor="email" className="text-sm font-medium text-[#0F172A]">
                      Alamat Email
                    </Label>
                    <div className="relative">
                      <Mail className="h-5 w-5 text-[#64748B] absolute left-4 top-1/2 -translate-y-1/2 pointer-events-none" />
                      <Input
                        id="email"
                        type="email"
                        value={email}
                        onChange={(e) => setEmail(e.target.value)}
                        placeholder="Masukkan alamat email Anda"
                        autoComplete="email"
                        className="h-12 pl-12 pr-4 rounded-xl border-[#E2E8F0] bg-white text-sm text-[#0F172A] placeholder:text-[#64748B] focus-visible:ring-[#1E4FD8]"
                      />
                    </div>
                  </div>

                  <div className="space-y-2">
                    <Label htmlFor="password" className="text-sm font-medium text-[#0F172A]">
                      Kata Sandi
                    </Label>
                    <div className="relative">
                      <Lock className="h-5 w-5 text-[#64748B] absolute left-4 top-1/2 -translate-y-1/2 pointer-events-none" />
                      <Input
                        id="password"
                        type={showPassword ? 'text' : 'password'}
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        placeholder="Masukkan kata sandi Anda"
                        autoComplete="current-password"
                        className="h-12 pl-12 pr-12 rounded-xl border-[#E2E8F0] bg-white text-sm text-[#0F172A] placeholder:text-[#64748B] focus-visible:ring-[#1E4FD8]"
                      />
                      <button
                        type="button"
                        onClick={() => setShowPassword((v) => !v)}
                        className="absolute right-4 top-1/2 -translate-y-1/2 text-[#64748B] hover:text-[#0F172A]"
                        aria-label="Toggle password"
                      >
                        {showPassword ? <EyeOff className="h-5 w-5" /> : <Eye className="h-5 w-5" />}
                      </button>
                    </div>
                  </div>

                  <div className="flex items-center justify-between pt-1">
                    <label className="flex items-center gap-2 text-sm text-[#0F172A] cursor-pointer select-none">
                      <input
                        type="checkbox"
                        checked={rememberMe}
                        onChange={(e) => setRememberMe(e.target.checked)}
                        className="h-[18px] w-[18px] rounded-[5px] border border-[#E2E8F0] accent-[#0F2A8F]"
                      />
                      <span>Ingat Saya</span>
                    </label>
                    <button
                      type="button"
                      onClick={() => {
                        setError('')
                        setSuccessMessage('')
                        setShowForgotPassword(true)
                      }}
                      className="text-sm font-semibold text-[#1E4FD8] hover:underline"
                    >
                      Lupa kata sandi?
                    </button>
                  </div>

                  <Button
                    type="submit"
                    disabled={loading}
                    className="w-full h-12 rounded-xl text-sm font-bold tracking-[0.8px] text-white border border-[#0F2A8F] shadow-[0_4px_12px_rgba(15,42,143,0.16)] bg-gradient-to-r from-[#0F2A8F] to-[#1E4FD8] hover:opacity-95"
                  >
                    {loading ? 'MEMPROSES...' : 'MASUK'}
                  </Button>
                </form>

                <div className="flex items-center justify-center gap-2 text-xs text-[#64748B]">
                  <ShieldCheck className="h-4 w-4" />
                  <span>Akses aman ke portal Anda</span>
                </div>
              </div>
            ) : (
              <div className="space-y-6">
                <div className="space-y-2">
                  <button
                    type="button"
                    onClick={() => {
                      setError('')
                      setShowForgotPassword(false)
                    }}
                    className="inline-flex items-center gap-1 text-sm font-medium text-[#1E4FD8] hover:underline"
                  >
                    <ChevronLeft className="h-4 w-4" />
                    Kembali ke Login
                  </button>
                  <h1 className="text-[24px] font-bold text-[#0F172A]">Atur Ulang Kata Sandi</h1>
                  <p className="text-sm text-[#64748B]">
                    Masukkan email, token reset, dan kata sandi baru Anda.
                  </p>
                </div>

                {error && (
                  <div className="flex items-center gap-2.5 rounded-xl border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-sm text-rose-700">
                    <AlertCircle className="h-4 w-4 shrink-0" />
                    <span>{error}</span>
                  </div>
                )}

                <form onSubmit={handleResetPassword} className="space-y-4">
                  <div className="space-y-2">
                    <Label htmlFor="reset-email">Alamat Email</Label>
                    <div className="relative">
                      <Mail className="h-5 w-5 text-[#64748B] absolute left-4 top-1/2 -translate-y-1/2 pointer-events-none" />
                      <Input
                        id="reset-email"
                        type="email"
                        value={resetEmail}
                        onChange={(e) => setResetEmail(e.target.value)}
                        placeholder="Masukkan alamat email Anda"
                        className="h-12 pl-12 pr-4 rounded-xl border-[#E2E8F0]"
                      />
                    </div>
                  </div>
                  <div className="space-y-2">
                    <Label htmlFor="reset-token">Token Reset</Label>
                    <div className="relative">
                      <KeyRound className="h-5 w-5 text-[#64748B] absolute left-4 top-1/2 -translate-y-1/2 pointer-events-none" />
                      <Input
                        id="reset-token"
                        value={resetToken}
                        onChange={(e) => setResetToken(e.target.value)}
                        placeholder="Masukkan token reset"
                        className="h-12 pl-12 pr-4 rounded-xl border-[#E2E8F0]"
                      />
                    </div>
                  </div>
                  <div className="space-y-2">
                    <Label htmlFor="new-password">Kata Sandi Baru</Label>
                    <div className="relative">
                      <Lock className="h-5 w-5 text-[#64748B] absolute left-4 top-1/2 -translate-y-1/2 pointer-events-none" />
                      <Input
                        id="new-password"
                        type="password"
                        value={newPassword}
                        onChange={(e) => setNewPassword(e.target.value)}
                        placeholder="Masukkan kata sandi baru"
                        className="h-12 pl-12 pr-4 rounded-xl border-[#E2E8F0]"
                      />
                    </div>
                  </div>
                  <Button
                    type="submit"
                    disabled={loading}
                    className="w-full h-12 rounded-xl text-sm font-bold tracking-[0.8px] text-white bg-gradient-to-r from-[#0F2A8F] to-[#1E4FD8]"
                  >
                    {loading ? 'MEMPROSES...' : 'ATUR ULANG KATA SANDI'}
                  </Button>
                </form>
              </div>
            )}
          </div>
        </div>

        {/* Footer */}
        <footer className="pt-8 text-center space-y-2 text-xs text-[#64748B]">
          <div className="flex flex-wrap items-center justify-center gap-3">
            <a
              href="https://www.ajnusa.com"
              target="_blank"
              rel="noopener noreferrer"
              className="hover:text-[#0F2A8F] transition-colors"
            >
              www.ajnusa.com
            </a>
            <span>|</span>
            <a
              href="https://www.jelantik.com"
              target="_blank"
              rel="noopener noreferrer"
              className="hover:text-[#0F2A8F] transition-colors"
            >
              www.jelantik.com
            </a>
            <span>|</span>
            <Link to="/privacy-policy" className="hover:text-[#0F2A8F] transition-colors">
              Kebijakan Privasi
            </Link>
          </div>
          <p>© PT. Artacomindo Jejaring Nusa</p>
        </footer>
      </div>

      {/* Right Panel: Brand Hero & Illustration */}
      <div
        className="hidden lg:flex lg:w-1/2 min-h-screen relative overflow-hidden flex-col items-center justify-center px-16"
        style={{
          background: 'linear-gradient(120deg, #0B1F6B 0%, #0F2A8F 65%, #1E4FD8 100%)',
        }}
      >
        {/* Background Glows & Rings */}
        <div className="absolute inset-0 pointer-events-none overflow-hidden">
          <div className="w-[480px] h-[480px] rounded-full bg-[#1E5BFF] opacity-35 blur-[56px] absolute left-[16%] top-[34%]" />
          <div className="w-[360px] h-[360px] rounded-full bg-[#2BB5F0] opacity-20 blur-[50px] absolute left-[39%] top-[24%]" />
          <div className="w-[668px] h-[668px] rounded-full border border-white/10 absolute left-1/2 top-[58%] -translate-x-1/2 -translate-y-1/2" />
          <div className="w-[544px] h-[544px] rounded-full border border-[#2BB5F0]/15 absolute left-1/2 top-[58%] -translate-x-1/2 -translate-y-1/2" />
          <span className="w-2 h-2 rounded-full bg-[#2BB5F0]/90 absolute left-[10%] top-[61%]" />
          <span className="w-1.5 h-1.5 rounded-full bg-[#FF6B3D] absolute right-[16%] top-[38%]" />
          <span className="w-1 h-1 rounded-full bg-white/55 absolute right-[24%] bottom-[6%]" />
        </div>

        {/* Center Content */}
        <div className="relative z-10 flex flex-col items-center gap-10 max-w-lg w-full">
          <div className="text-center space-y-3">
            <h2 className="text-4xl font-semibold text-white leading-tight">
              Semua layanan, satu portal.
            </h2>
            <p className="text-base font-medium text-white/80">
              Portal FTTH &amp; Billing Ajnusa V5.0
            </p>
          </div>

          <div className="relative w-full flex items-center justify-center">
            <img
              src={loginIllustration}
              alt="Ilustrasi Portal FTTH & Billing"
              className="w-full max-w-[460px] h-auto object-contain drop-shadow-2xl"
            />
          </div>
        </div>

        {/* Floating Glassmorphic Badges */}
        <div className="absolute left-12 top-[27%] z-20 flex items-center gap-2.5 px-4 h-16 rounded-[18px] bg-[#0B1F6B]/75 backdrop-blur-md border border-white/15 shadow-[0_10px_24px_-4px_rgba(3,6,28,0.2)]">
          <div className="w-8 h-8 rounded-[10px] bg-[#2BB5F0]/15 flex items-center justify-center">
            <Activity className="h-4 w-4 text-[#2BB5F0]" />
          </div>
          <span className="text-[13px] font-medium text-white">Monitoring jaringan</span>
        </div>

        <div className="absolute right-12 bottom-[10%] z-20 flex items-center gap-2.5 px-4 h-16 rounded-[18px] bg-[#0B1F6B]/75 backdrop-blur-md border border-white/15 shadow-[0_10px_24px_-4px_rgba(3,6,28,0.2)]">
          <div className="w-8 h-8 rounded-[10px] bg-[#FF6B3D]/15 flex items-center justify-center">
            <Receipt className="h-4 w-4 text-[#FF6B3D]" />
          </div>
          <span className="text-[13px] font-medium text-white">Billing terintegrasi</span>
        </div>
      </div>
      </div>

      {showMaintenanceModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/55 backdrop-blur-sm p-4">
          <div className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-8 text-center shadow-2xl space-y-5">
            <img
              src={underMaintenance3d}
              alt="Under Maintenance"
              className="mx-auto h-40 w-auto object-contain"
            />

            <div className="space-y-2">
              <span className="inline-block rounded-full bg-amber-100 px-3 py-1 text-xs font-semibold text-amber-800">
                UNDER MAINTENANCE
              </span>
              <h2 className="text-2xl font-bold text-[#0F172A]">
                Sistem Sedang Maintenance
              </h2>
              <p className="text-sm leading-relaxed text-[#64748B]">
                {maintenanceMode.message || 'Sistem sedang dalam tahap pemeliharaan. Silakan coba kembali beberapa saat lagi.'}
              </p>
            </div>

            <div className="pt-2 space-y-3">
              <Button
                type="button"
                onClick={() => void fetchMaintenanceStatus()}
                disabled={maintenanceLoading}
                className="w-full h-11 rounded-xl bg-gradient-to-r from-[#0F2A8F] to-[#1E4FD8] text-white font-semibold"
              >
                <RefreshCw className={`mr-2 h-4 w-4 ${maintenanceLoading ? 'animate-spin' : ''}`} />
                {maintenanceLoading ? 'Memeriksa Status...' : 'Muat Ulang Status'}
              </Button>
              <button
                type="button"
                onClick={() => setBypassMaintenance(true)}
                className="text-xs font-medium text-[#64748B] hover:text-[#0F2A8F] hover:underline"
              >
                Login Khusus Admin
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
