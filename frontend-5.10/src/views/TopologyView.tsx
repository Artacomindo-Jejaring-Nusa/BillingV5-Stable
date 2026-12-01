import { useCallback, useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import {
  ArrowLeft,
  Network,
  RefreshCw,
  Router,
  Server,
  User,
  Wifi,
  X,
} from 'lucide-react'
import apiClient from '@/services/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'

interface TopologyNode {
  id?: string | number
  name: string
  type?: string
  category?: number | string
  status?: string
  ip?: string
  mac?: string
  kapasitas?: string
  inbound?: string
  outbound?: string
  children?: TopologyNode[]
}

interface TopologyLink {
  source: string | number
  target: string | number
}

interface TopologyResponse {
  nodes?: TopologyNode[]
  links?: TopologyLink[]
  categories?: Array<{ name: string }>
  name?: string
  type?: string
  children?: TopologyNode[]
}

const DEVICE_COLORS: Record<string, string> = {
  'Server Router Core': '#1976D2',
  OLT: '#4CAF50',
  ODP: '#FF9800',
  OKN: '#795548',
  Pelanggan: '#607D8B',
}

function getDeviceIcon(type?: string) {
  switch (type) {
    case 'Server Router Core':
      return Server
    case 'OLT':
      return Router
    case 'ODP':
      return Network
    case 'OKN':
      return Wifi
    default:
      return User
  }
}

function buildTreeFromGraph(data: TopologyResponse): TopologyNode[] {
  if (!data.nodes || data.nodes.length === 0) return []
  const categories = data.categories || []
  const nodeMap = new Map<string, TopologyNode>()
  const childIds = new Set<string>()

  data.nodes.forEach((n, idx) => {
    const key = String(n.id ?? n.name ?? idx)
    const catName =
      typeof n.category === 'number' && categories[n.category]
        ? categories[n.category].name
        : n.type || String(n.category || 'Pelanggan')
    nodeMap.set(key, { ...n, type: n.type || catName, children: [] })
  })

  ;(data.links || []).forEach((l) => {
    const parent = nodeMap.get(String(l.source))
    const child = nodeMap.get(String(l.target))
    if (parent && child) {
      parent.children = parent.children || []
      parent.children.push(child)
      childIds.add(String(l.target))
    }
  })

  const roots: TopologyNode[] = []
  nodeMap.forEach((node, key) => {
    if (!childIds.has(key)) roots.push(node)
  })
  return roots.length > 0 ? roots : Array.from(nodeMap.values())
}

function TreeNodeItem({
  node,
  depth = 0,
  selected,
  onSelect,
}: {
  node: TopologyNode
  depth?: number
  selected: TopologyNode | null
  onSelect: (node: TopologyNode) => void
}) {
  const Icon = getDeviceIcon(node.type)
  const color = DEVICE_COLORS[node.type || ''] || '#64748b'
  const isSelected = selected?.name === node.name && selected?.ip === node.ip

  return (
    <div className={depth > 0 ? 'ml-6 border-l border-border pl-4 mt-2' : 'mt-2'}>
      <button
        type="button"
        onClick={() => onSelect(node)}
        className={`w-full text-left flex items-center justify-between gap-3 rounded-lg border px-3 py-2 transition-colors ${
          isSelected
            ? 'border-primary bg-primary/5'
            : 'border-border bg-card hover:bg-muted/50'
        }`}
      >
        <div className="flex items-center gap-2.5 min-w-0">
          <span
            className="h-2.5 w-2.5 rounded-full shrink-0"
            style={{ backgroundColor: color }}
          />
          <Icon className="h-4 w-4 shrink-0 text-muted-foreground" />
          <div className="min-w-0">
            <p className="text-sm font-medium truncate">{node.name}</p>
            <p className="text-xs text-muted-foreground truncate">
              {node.type || 'Perangkat'}
              {node.ip ? ` • ${node.ip}` : ''}
            </p>
          </div>
        </div>
        {node.status && (
          <Badge
            variant="outline"
            className={
              node.status.toLowerCase() === 'up' || node.status.toLowerCase() === 'online'
                ? 'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/40 dark:text-emerald-300'
                : 'bg-rose-50 text-rose-700 border-rose-200 dark:bg-rose-950/40 dark:text-rose-300'
            }
          >
            {node.status}
          </Badge>
        )}
      </button>

      {node.children && node.children.length > 0 && (
        <div className="space-y-1">
          {node.children.map((child, idx) => (
            <TreeNodeItem
              key={`${child.name}-${idx}`}
              node={child}
              depth={depth + 1}
              selected={selected}
              onSelect={onSelect}
            />
          ))}
        </div>
      )}
    </div>
  )
}

export function TopologyView() {
  const { olt_id } = useParams<{ olt_id: string }>()
  const navigate = useNavigate()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [roots, setRoots] = useState<TopologyNode[]>([])
  const [selectedNode, setSelectedNode] = useState<TopologyNode | null>(null)

  const loadTopology = useCallback(async () => {
    if (!olt_id) return
    setLoading(true)
    setError(null)
    setSelectedNode(null)
    try {
      const res = await apiClient.get<TopologyResponse>(`/topology/olt/${olt_id}`)
      const data = res.data
      if (data.nodes) {
        setRoots(buildTreeFromGraph(data))
      } else if (data.name) {
        setRoots([data as TopologyNode])
      } else {
        setRoots([])
      }
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Gagal memuat data topologi OLT'
      setError(msg)
      setRoots([])
    } finally {
      setLoading(false)
    }
  }, [olt_id])

  useEffect(() => {
    loadTopology()
  }, [loadTopology])

  const SelectedIcon = getDeviceIcon(selectedNode?.type)

  return (
    <div className="p-4 md:p-6 space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <Button variant="outline" size="icon" onClick={() => navigate(-1)}>
            <ArrowLeft className="h-4 w-4" />
          </Button>
          <div>
            <h1 className="text-2xl font-bold tracking-tight">Topologi Jaringan OLT</h1>
            <p className="text-sm text-muted-foreground">
              Visualisasi hierarki infrastruktur OLT #{olt_id}
            </p>
          </div>
        </div>
        <Button variant="outline" onClick={loadTopology} disabled={loading}>
          <RefreshCw className={`h-4 w-4 mr-2 ${loading ? 'animate-spin' : ''}`} />
          Refresh
        </Button>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
        <Card className={selectedNode ? 'lg:col-span-8' : 'lg:col-span-12'}>
          <CardHeader className="pb-3">
            <div className="flex flex-wrap items-center gap-4">
              {Object.entries(DEVICE_COLORS).map(([type, color]) => (
                <div key={type} className="flex items-center gap-2 text-xs text-muted-foreground">
                  <span className="h-2.5 w-2.5 rounded-full" style={{ backgroundColor: color }} />
                  <span>{type}</span>
                </div>
              ))}
            </div>
          </CardHeader>
          <CardContent>
            {loading ? (
              <div className="space-y-3">
                <Skeleton className="h-12 w-full" />
                <Skeleton className="h-12 w-5/6 ml-6" />
                <Skeleton className="h-12 w-4/6 ml-12" />
              </div>
            ) : error ? (
              <div className="text-center py-12 text-sm text-muted-foreground">
                <p className="text-destructive font-medium mb-2">{error}</p>
                <Button variant="outline" size="sm" onClick={loadTopology}>
                  Coba Lagi
                </Button>
              </div>
            ) : roots.length === 0 ? (
              <div className="text-center py-12 text-sm text-muted-foreground">
                Belum ada data topologi untuk OLT ini.
              </div>
            ) : (
              <div className="space-y-2">
                {roots.map((root, idx) => (
                  <TreeNodeItem
                    key={`${root.name}-${idx}`}
                    node={root}
                    selected={selectedNode}
                    onSelect={setSelectedNode}
                  />
                ))}
              </div>
            )}
          </CardContent>
        </Card>

        {selectedNode && (
          <Card className="lg:col-span-4 h-fit">
            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-3">
              <CardTitle className="text-base flex items-center gap-2">
                <SelectedIcon className="h-4 w-4 text-primary" />
                Detail Perangkat
              </CardTitle>
              <Button variant="ghost" size="icon" className="h-7 w-7" onClick={() => setSelectedNode(null)}>
                <X className="h-4 w-4" />
              </Button>
            </CardHeader>
            <CardContent className="space-y-3 text-sm">
              <div>
                <p className="text-xs text-muted-foreground">Nama</p>
                <p className="font-medium">{selectedNode.name}</p>
              </div>
              {selectedNode.ip && (
                <div>
                  <p className="text-xs text-muted-foreground">IP Address</p>
                  <p className="font-mono text-xs">{selectedNode.ip}</p>
                </div>
              )}
              {selectedNode.mac && (
                <div>
                  <p className="text-xs text-muted-foreground">MAC Address</p>
                  <p className="font-mono text-xs">{selectedNode.mac}</p>
                </div>
              )}
              <div>
                <p className="text-xs text-muted-foreground">Tipe</p>
                <p>{selectedNode.type || '-'}</p>
              </div>
              {selectedNode.status && (
                <div>
                  <p className="text-xs text-muted-foreground mb-1">Status</p>
                  <Badge variant="outline">{selectedNode.status}</Badge>
                </div>
              )}
              {selectedNode.inbound && (
                <div>
                  <p className="text-xs text-muted-foreground">Inbound</p>
                  <p className="text-emerald-600 font-medium">{selectedNode.inbound}</p>
                </div>
              )}
              {selectedNode.outbound && (
                <div>
                  <p className="text-xs text-muted-foreground">Outbound</p>
                  <p className="text-amber-600 font-medium">{selectedNode.outbound}</p>
                </div>
              )}
              {selectedNode.kapasitas && (
                <div>
                  <p className="text-xs text-muted-foreground">Kapasitas</p>
                  <p>{selectedNode.kapasitas}</p>
                </div>
              )}
            </CardContent>
          </Card>
        )}
      </div>
    </div>
  )
}
