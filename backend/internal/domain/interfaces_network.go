package domain

import "context"

// MikrotikRepository defines database operations for MikrotikServer
type MikrotikRepository interface {
	GetAll(ctx context.Context) ([]MikrotikServer, error)
	GetByID(ctx context.Context, id uint64) (*MikrotikServer, error)
	Create(ctx context.Context, server *MikrotikServer) error
	Update(ctx context.Context, server *MikrotikServer) error
	Delete(ctx context.Context, id uint64) error
	GetByName(ctx context.Context, name string) (*MikrotikServer, error)
	GetByNames(ctx context.Context, names []string) ([]MikrotikServer, error)
}

// MikrotikUsecase defines business logic for MikrotikServer
type MikrotikUsecase interface {
	FetchAll(ctx context.Context) ([]MikrotikServer, error)
	GetByID(ctx context.Context, id uint64) (*MikrotikServer, error)
	Store(ctx context.Context, server *MikrotikServer) error
	Update(ctx context.Context, id uint64, server *MikrotikServer) error
	Delete(ctx context.Context, id uint64) error
	TestConnection(ctx context.Context, id uint64) (map[string]interface{}, *MikrotikServer, error)
}

// DataTeknisRepository defines database operations for DataTeknis
type DataTeknisRepository interface {
	GetAll(ctx context.Context, skip, limit int, search string, olt string, profile string, vlan string, onuPowerMin, onuPowerMax *int) ([]DataTeknis, int64, error)
	GetByID(ctx context.Context, id uint64) (*DataTeknis, error)
	GetByPelangganID(ctx context.Context, pelangganID uint64) (*DataTeknis, error)
	Create(ctx context.Context, data *DataTeknis) error
	Update(ctx context.Context, data *DataTeknis) error
	Delete(ctx context.Context, id uint64) error
	GetAvailableOLT(ctx context.Context) ([]string, error)
	GetAvailableProfiles(ctx context.Context) ([]string, error)
	GetAvailableVlans(ctx context.Context) ([]string, error)
	GetOnuPowerRanges(ctx context.Context) (*int, *int, error)
	CheckIPAddress(ctx context.Context, ip string, excludeID *uint64) (bool, error)
	GetOdpByCode(ctx context.Context, code string) (*ODP, error)
	GetOdpByCodes(ctx context.Context, codes []string) ([]ODP, error)
	GetPendingSync(ctx context.Context) ([]DataTeknis, error)
	GetUnconfiguredPelanggan(ctx context.Context, search string) ([]Pelanggan, error)
}

// DataTeknisFilterParams holds filter parameters for Data Teknis export
type DataTeknisFilterParams struct {
	Search      string
	Olt         string
	Profile     string
	Vlan        string
	OnuPowerMin *int
	OnuPowerMax *int
}

// DataTeknisUsecase defines business logic for DataTeknis
type DataTeknisUsecase interface {
	FetchAll(ctx context.Context, skip, limit int, search string, olt string, profile string, vlan string, onuPowerMin, onuPowerMax *int) ([]DataTeknis, int64, error)
	GetByID(ctx context.Context, id uint64) (*DataTeknis, error)
	GetByPelangganID(ctx context.Context, pelangganID uint64) (*DataTeknis, error)
	Store(ctx context.Context, data *DataTeknis) error
	Update(ctx context.Context, id uint64, data *DataTeknis) error
	Delete(ctx context.Context, id uint64) error
	GetAvailableOLT(ctx context.Context) ([]string, error)
	GetAvailableProfiles(ctx context.Context) ([]string, error)
	GetAvailableVlans(ctx context.Context) ([]string, error)
	GetOnuPowerRanges(ctx context.Context) (map[string]int, error)
	CheckIPAddress(ctx context.Context, ip string, excludeID *uint64) (bool, error)
	GetAvailableProfilesForPackage(ctx context.Context, packageID uint64, pelangganID uint64, mikrotikServerID *uint64) ([]map[string]interface{}, error)
	GetLastUsedIP(ctx context.Context, mikrotikServerID uint64) (map[string]interface{}, error)
	GetUnconfiguredPelanggan(ctx context.Context, search string) ([]map[string]interface{}, error)
	GetPelangganDetail(ctx context.Context, pelangganID uint64) (map[string]interface{}, error)
	ImportFromCSV(ctx context.Context, csvContent string) (int, error)
	Export(ctx context.Context, format string, filters DataTeknisFilterParams) ([]byte, string, error)
	AutoSyncProfileForPelanggan(ctx context.Context, pelangganID uint64, paket *PaketLayanan) (string, error)
	GetLiveONU(ctx context.Context, id uint64) (*ZTEONUDetail, error)
	GetLiveTraffic(ctx context.Context, id uint64) (*PPPoELiveTraffic, error)
	SyncLiveOnuPower(ctx context.Context, id uint64, power float64) error
	GetDetectedONUs(ctx context.Context, oltName string, pon int, board int) ([]ZTEONUInfo, error)
	BulkSyncOLT(ctx context.Context, oltName string) (*BulkSyncResult, error)
}

// PPPoELiveTraffic holds live active session info and traffic rates from MikroTik RouterOS.
type PPPoELiveTraffic struct {
	Online    bool   `json:"online"`
	Username  string `json:"username"`
	Interface string `json:"interface"`
	Address   string `json:"address"`
	CallerID  string `json:"caller_id"`
	Uptime    string `json:"uptime"`
	Service   string `json:"service"`
	TxBps     int64  `json:"tx_bps"`
	RxBps     int64  `json:"rx_bps"`
	TxBytes   int64  `json:"tx_bytes"`
	RxBytes   int64  `json:"rx_bytes"`
	Timestamp int64  `json:"timestamp"`
}

// BulkSyncResult represents the summary response of bulk OLT synchronization.
type BulkSyncResult struct {
	OLTName      string         `json:"olt_name"`
	TotalScanned int            `json:"total_scanned"`
	TotalMatched int            `json:"total_matched"`
	UpdatedCount int            `json:"updated_count"`
	Details      []BulkSyncItem `json:"details"`
}

// BulkSyncItem represents a single matched customer ONU during bulk sync.
type BulkSyncItem struct {
	IDPelanggan string `json:"id_pelanggan"`
	Nama        string `json:"nama"`
	IP          string `json:"ip"`
	PON         int    `json:"pon"`
	Board       int    `json:"board"`
	ONUID       int    `json:"onu_id"`
	SN          string `json:"sn"`
	RxPower     string `json:"rx_power"`
	Status      string `json:"status"`
}

// CustomerDeviceInfo represents mapping data between customer, PPPoE username, and device SN/MAC.
type CustomerDeviceInfo struct {
	IDPelanggan string `json:"id_pelanggan"`
	Nama        string `json:"nama"`
	SN          string `json:"sn"`
}

// OLTRepository defines database operations for OLT
type OLTRepository interface {
	GetAll(ctx context.Context) ([]OLT, error)
	GetByID(ctx context.Context, id uint64) (*OLT, error)
	Create(ctx context.Context, olt *OLT) error
	Update(ctx context.Context, olt *OLT) error
	Delete(ctx context.Context, id uint64) error
	GetCustomerDeviceInfoMap(ctx context.Context) (map[string]CustomerDeviceInfo, []CustomerDeviceInfo, error)
}

// OLTUsecase defines business logic for OLT
type OLTUsecase interface {
	FetchAll(ctx context.Context) ([]OLT, error)
	GetByID(ctx context.Context, id uint64) (*OLT, error)
	Store(ctx context.Context, olt *OLT) error
	Update(ctx context.Context, id uint64, olt *OLT) error
	Delete(ctx context.Context, id uint64) error
	TestConnection(ctx context.Context, id uint64) (string, error)
	GetUplinks(ctx context.Context, id uint64) (*ZTEUplinksData, error)
	GetONUs(ctx context.Context, id uint64, board int, pon int) ([]ZTEONUInfo, error)
	GetPaginatedONUs(ctx context.Context, id uint64, board int, pon int, page int, limit int) (*ZTEPaginatedONUs, error)
	GetONUDetail(ctx context.Context, id uint64, board int, pon int, onuID int) (*ZTEONUDetail, error)
	GetEmptyONUIDs(ctx context.Context, id uint64, board int, pon int) ([]int, error)
	GetONUSerials(ctx context.Context, id uint64, board int, pon int, noCache bool) ([]ONUSerialInfo, error)
	ClearCache(ctx context.Context, id uint64, board int, pon int) error
}

// ODCRepository defines database operations for ODC
type ODCRepository interface {
	GetAll(ctx context.Context) ([]ODC, error)
	GetByID(ctx context.Context, id uint64) (*ODC, error)
	Create(ctx context.Context, odc *ODC) error
	Update(ctx context.Context, odc *ODC) error
	Delete(ctx context.Context, id uint64) error
}

// ODCUsecase defines business logic for ODC
type ODCUsecase interface {
	FetchAll(ctx context.Context) ([]ODC, error)
	GetByID(ctx context.Context, id uint64) (*ODC, error)
	Store(ctx context.Context, odc *ODC) error
	Update(ctx context.Context, id uint64, odc *ODC) error
	Delete(ctx context.Context, id uint64) error
}

// ODPRepository defines database operations for ODP
type ODPRepository interface {
	GetAll(ctx context.Context) ([]ODP, error)
	GetByID(ctx context.Context, id uint64) (*ODP, error)
	Create(ctx context.Context, odp *ODP) error
	Update(ctx context.Context, odp *ODP) error
	Delete(ctx context.Context, id uint64) error
	BatchUpsert(ctx context.Context, odps []ODP) (int, error)
	UpdateCoordinates(ctx context.Context, id uint64, lat, lng float64) error
	GetNetworkMapData(ctx context.Context) (*NetworkMapData, error)
	UpdateNodeCoordinate(ctx context.Context, nodeType string, id uint64, lat, lng float64) error
}

// ODPUsecase defines business logic for ODP
type ODPUsecase interface {
	FetchAll(ctx context.Context) ([]ODP, error)
	GetByID(ctx context.Context, id uint64) (*ODP, error)
	Store(ctx context.Context, odp *ODP) error
	Update(ctx context.Context, id uint64, odp *ODP) error
	Delete(ctx context.Context, id uint64) error
	BatchImport(ctx context.Context, items []BatchODPItem) (int, error)
	UpdateCoordinates(ctx context.Context, id uint64, lat, lng float64) error
	GetNetworkMapData(ctx context.Context) (*NetworkMapData, error)
	UpdateNodeCoordinate(ctx context.Context, nodeType string, id uint64, lat, lng float64) error
}


