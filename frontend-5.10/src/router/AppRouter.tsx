import { Suspense, lazy, useEffect } from 'react'
import { BrowserRouter, HashRouter, Navigate, Route, Routes, useNavigate } from 'react-router-dom'
import { setApiNavigateHandler } from '@/services/api'
import { GuestRoute, HomeRedirect, PermissionRoute, ProtectedRoute } from './guards'
import { PlaceholderPage } from '@/components/PlaceholderPage'
import { DefaultLayout } from '@/layouts/DefaultLayout'
import { NotFoundView } from '@/views/NotFoundView'
import { NetworkErrorView } from '@/views/NetworkErrorView'

const LoginView = lazy(() => import('@/views/LoginView').then((m) => ({ default: m.LoginView })))
const PrivacyPolicyView = lazy(() => import('@/views/PrivacyPolicyView').then((m) => ({ default: m.PrivacyPolicyView })))
const DashboardView = lazy(() => import('@/views/DashboardView').then((m) => ({ default: m.DashboardView })))
const DashboardPelangganView = lazy(() => import('@/views/DashboardPelangganView').then((m) => ({ default: m.DashboardPelangganView })))
const RevenueReportView = lazy(() => import('@/views/RevenueReportView').then((m) => ({ default: m.RevenueReportView })))
const TVMonitoringView = lazy(() => import('@/views/TVMonitoringView').then((m) => ({ default: m.TVMonitoringView })))
const PelangganView = lazy(() => import('@/views/PelangganView').then((m) => ({ default: m.PelangganView })))
const DataTeknisView = lazy(() => import('@/views/DataTeknisView').then((m) => ({ default: m.DataTeknisView })))
const LanggananView = lazy(() => import('@/views/LanggananView').then((m) => ({ default: m.LanggananView })))
const HargaLayananView = lazy(() => import('@/views/HargaLayananView').then((m) => ({ default: m.HargaLayananView })))
const InvoicesView = lazy(() => import('@/views/InvoicesView').then((m) => ({ default: m.InvoicesView })))
const DiskonView = lazy(() => import('@/views/DiskonView').then((m) => ({ default: m.DiskonView })))
const PerubahanLayananView = lazy(() =>
  import('@/views/PerubahanLayananView').then((m) => ({ default: m.PerubahanLayananView })),
)
const CalculatorView = lazy(() => import('@/views/CalculatorView').then((m) => ({ default: m.CalculatorView })))
const KalkulatorDiskonView = lazy(() => import('@/views/KalkulatorDiskonView').then((m) => ({ default: m.KalkulatorDiskonView })))
const SKView = lazy(() => import('@/views/SKView').then((m) => ({ default: m.SKView })))
const TopologyView = lazy(() => import('@/views/TopologyView').then((m) => ({ default: m.TopologyView })))
const SKManagementView = lazy(() => import('@/views/SKManagementView').then((m) => ({ default: m.SKManagementView })))
const SystemSettingsView = lazy(() => import('@/views/SystemSettingsView').then((m) => ({ default: m.SystemSettingsView })))
const ApiKeysView = lazy(() => import('@/views/ApiKeysView').then((m) => ({ default: m.ApiKeysView })))
const GlobalSearchResultsView = lazy(() => import('@/views/GlobalSearchResultsView').then((m) => ({ default: m.GlobalSearchResultsView })))
const CustomerChatView = lazy(() => import('@/views/CustomerChatView').then((m) => ({ default: m.CustomerChatView })))
const TroubleTicketView = lazy(() => import('@/views/TroubleTicketView').then((m) => ({ default: m.TroubleTicketView })))
const TroubleTicketActionView = lazy(() => import('@/views/TroubleTicketActionView').then((m) => ({ default: m.TroubleTicketActionView })))
const TroubleTicketReportView = lazy(() => import('@/views/TroubleTicketReportView').then((m) => ({ default: m.TroubleTicketReportView })))
const MikrotikView = lazy(() => import('@/views/MikrotikView').then((m) => ({ default: m.MikrotikView })))
const OLTView = lazy(() => import('@/views/OLTView').then((m) => ({ default: m.OLTView })))
const ODPView = lazy(() => import('@/views/ODPView').then((m) => ({ default: m.ODPView })))
const InventoryView = lazy(() => import('@/views/InventoryView').then((m) => ({ default: m.InventoryView })))
const UsersView = lazy(() => import('@/views/UsersView').then((m) => ({ default: m.UsersView })))
const RolesView = lazy(() => import('@/views/RolesView').then((m) => ({ default: m.RolesView })))
const PermissionsView = lazy(() => import('@/views/PermissionsView').then((m) => ({ default: m.PermissionsView })))
const ActivityLogView = lazy(() => import('@/views/ActivityLogView').then((m) => ({ default: m.ActivityLogView })))

function ApiNavigationBinder() {
  const navigate = useNavigate()
  useEffect(() => {
    setApiNavigateHandler((to) => navigate(to))
  }, [navigate])
  return null
}

function AppRoutes() {
  return (
    <>
      <ApiNavigationBinder />
      <Suspense fallback={<div className="flex min-h-screen items-center justify-center text-sm text-muted-foreground">Memuat…</div>}>
        <Routes>
        <Route element={<ProtectedRoute />}>
          <Route element={<DefaultLayout />}>
          <Route path="/" element={<HomeRedirect />} />
          <Route
            path="/dashboard"
            element={
              <PermissionRoute permission="view_dashboard">
                <DashboardView />
              </PermissionRoute>
            }
          />
          <Route
            path="/dashboard-pelanggan"
            element={
              <PermissionRoute permission="view_dashboard_pelanggan">
                <DashboardPelangganView />
              </PermissionRoute>
            }
          />
          <Route
            path="/reports/revenue"
            element={
              <PermissionRoute permission="view_reports_revenue">
                <RevenueReportView />
              </PermissionRoute>
            }
          />

          <Route path="/pelanggan" element={<PermissionRoute permission="view_pelanggan"><PelangganView /></PermissionRoute>} />
          <Route path="/langganan" element={<PermissionRoute permission="view_langganan"><LanggananView /></PermissionRoute>} />
          <Route
            path="/perubahan-layanan"
            element={
              <PermissionRoute permission="view_langganan">
                <PerubahanLayananView />
              </PermissionRoute>
            }
          />
          <Route path="/langganan/:id/edit" element={<PermissionRoute permission="view_langganan"><LanggananView /></PermissionRoute>} />
          <Route path="/invoices" element={<PermissionRoute permission="view_invoices"><InvoicesView /></PermissionRoute>} />
          <Route path="/harga-layanan" element={<PermissionRoute permission="view_brand_&_paket"><HargaLayananView /></PermissionRoute>} />
          <Route
            path="/diskon"
            element={
              <PermissionRoute permissions={['view_diskon', 'manage_diskon']}>
                <DiskonView />
              </PermissionRoute>
            }
          />
          <Route
            path="/kalkulator"
            element={
              <PermissionRoute permissions={['view_simulasi_harga', 'use_calculator']}>
                <CalculatorView />
              </PermissionRoute>
            }
          />
          <Route
            path="/kalkulator-diskon"
            element={
              <PermissionRoute permissions={['view_simulasi_harga', 'use_calculator']}>
                <KalkulatorDiskonView />
              </PermissionRoute>
            }
          />

          <Route
            path="/trouble-tickets"
            element={
              <PermissionRoute permissions={['view_trouble_tickets']}>
                <TroubleTicketView />
              </PermissionRoute>
            }
          />
          <Route
            path="/trouble-tickets/:id"
            element={
              <PermissionRoute permissions={['view_trouble_tickets']}>
                <TroubleTicketActionView />
              </PermissionRoute>
            }
          />
          <Route
            path="/trouble-tickets/:id/action"
            element={
              <PermissionRoute permissions={['view_trouble_tickets']}>
                <TroubleTicketActionView />
              </PermissionRoute>
            }
          />
          <Route
            path="/trouble-tickets/reports"
            element={
              <PermissionRoute permissions={['view_trouble_tickets']}>
                <TroubleTicketReportView />
              </PermissionRoute>
            }
          />
          <Route
            path="/customer-chat"
            element={
              <PermissionRoute permission="view_customer_chat">
                <CustomerChatView />
              </PermissionRoute>
            }
          />

          <Route path="/data-teknis" element={<PermissionRoute permission="view_data_teknis"><DataTeknisView /></PermissionRoute>} />
          <Route path="/mikrotik" element={<PermissionRoute permission="view_mikrotik_servers"><MikrotikView /></PermissionRoute>} />
          <Route
            path="/network-management/olt"
            element={
              <PermissionRoute permission="view_olt">
                <OLTView />
              </PermissionRoute>
            }
          />
          <Route
            path="/odp-management"
            element={
              <PermissionRoute permission="view_odp_management">
                <ODPView />
              </PermissionRoute>
            }
          />
          <Route path="/topology/olt/:olt_id" element={<TopologyView />} />
          <Route path="/traffic-monitoring" element={<PlaceholderPage title="Traffic Monitoring" taskNumber={7} />} />
          <Route path="/monitoring-tv" element={<TVMonitoringView />} />
          <Route path="/inventory" element={<PermissionRoute permission="view_inventory"><InventoryView /></PermissionRoute>} />

          <Route path="/users" element={<PermissionRoute permission="view_users"><UsersView /></PermissionRoute>} />
          <Route path="/roles" element={<PermissionRoute permission="view_roles"><RolesView /></PermissionRoute>} />
          <Route path="/permissions" element={<PermissionRoute permission="view_permissions"><PermissionsView /></PermissionRoute>} />
          <Route path="/syarat-ketentuan" element={<SKView />} />
          <Route
            path="/management/sk"
            element={
              <PermissionRoute permission="manage_sk">
                <SKManagementView />
              </PermissionRoute>
            }
          />
          <Route
            path="/activity-logs"
            element={
              <PermissionRoute permissions={['view_activity_log']}>
                <ActivityLogView />
              </PermissionRoute>
            }
          />
          <Route
            path="/global-search-results"
            element={
              <PermissionRoute
                permissions={['view_pelanggan', 'view_langganan', 'view_activity_log', 'view_trouble_tickets', 'view_invoices']}
              >
                <GlobalSearchResultsView />
              </PermissionRoute>
            }
          />
          <Route path="/management/settings" element={<SystemSettingsView />} />
          <Route path="/management/api-keys" element={<ApiKeysView />} />
          </Route>
        </Route>

        <Route element={<GuestRoute />}>
          <Route path="/login" element={<LoginView />} />
        </Route>

        <Route path="/tv-monitoring" element={<TVMonitoringView />} />
        <Route path="/tv" element={<Navigate to="/tv-monitoring" replace />} />
        <Route path="/privacy-policy" element={<PrivacyPolicyView />} />
        <Route path="/kebijakan-privasi" element={<PrivacyPolicyView />} />
        <Route path="/network-error" element={<NetworkErrorView />} />
        <Route path="/404" element={<NotFoundView />} />
        <Route path="*" element={<NotFoundView />} />
      </Routes>
      </Suspense>
    </>
  )
}

export function AppRouter() {
  const isElectron = typeof window !== 'undefined' && 'electronAPI' in window
  if (isElectron) {
    return (
      <HashRouter>
        <AppRoutes />
      </HashRouter>
    )
  }
  return (
    <BrowserRouter>
      <AppRoutes />
    </BrowserRouter>
  )
}
