package lvm

import (
	"errors"
	"math"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

const extentBytes uint64 = 4 * 1024 * 1024
const chunkBytes uint64 = 64 * 1024
const metadataMaxThins = 256
const maxPoolVolumes = 32

type CapacityPolicy struct {
	ExtentBytes      uint64 `json:"extentBytes,string"`
	ChunkBytes       uint64 `json:"chunkBytes,string"`
	MetadataBytes    uint64 `json:"metadataBytes,string"`
	SpareBytes       uint64 `json:"spareBytes,string"`
	VGReserveBytes   uint64 `json:"vgReserveBytes,string"`
	DataBytes        uint64 `json:"dataBytes,string"`
	VGBytes          uint64 `json:"vgBytes,string"`
	MaxVolumes       int    `json:"maxVolumes"`
	MetadataMaxThins int    `json:"metadataMaxThins"`
}

// Reserve is physical, independent from thin logical capacity. The native
// metadata estimator covers the whole source and 256 thins; double it, with a
// measured 16 MiB floor (M05 kernel's 4 MiB metadata low-watermark plus initial
// metadata and allocation headroom). This is MiB metadata, not prototype GiB.
func policy(sourceBytes, estimatedMetadata uint64) (CapacityPolicy, error) {
	p := CapacityPolicy{ExtentBytes: extentBytes, ChunkBytes: chunkBytes, MaxVolumes: maxPoolVolumes, MetadataMaxThins: metadataMaxThins}
	if sourceBytes < 256*1024*1024 || sourceBytes > 1<<44 || estimatedMetadata == 0 || estimatedMetadata > math.MaxUint64/2-extentBytes {
		return p, errors.New("LVM_CAPACITY_UNVALIDATED: 来源需为256 MiB至16 TiB，且元数据估算必须可信")
	}
	p.MetadataBytes = max(16*1024*1024, (2*estimatedMetadata+extentBytes-1)/extentBytes*extentBytes)
	if p.MetadataBytes > 1<<30 {
		return p, errors.New("LVM_METADATA_SIZE_UNVALIDATED")
	}
	p.SpareBytes = p.MetadataBytes
	p.VGReserveBytes = 2*p.MetadataBytes + 4*extentBytes
	p.VGBytes = (sourceBytes - 1024*1024) / extentBytes * extentBytes
	reserved := p.MetadataBytes + p.SpareBytes + p.VGReserveBytes
	if p.VGBytes <= reserved || p.VGBytes-reserved < 128*1024*1024 {
		return p, errors.New("LVM_SPACE_INSUFFICIENT: 元数据、备用元数据和维护余量后空间不足")
	}
	p.DataBytes = (p.VGBytes - reserved) / extentBytes * extentBytes
	return p, nil
}

// Allocation uses exact kernel block counters. There is no oversubscription:
// registered logical limits together must fit physical pool data. Unknown and
// low metadata headroom stop new allocation, including when data is still free.
// CheckPoolWrite is shared with application handoff and startup. Filesystem
// free space cannot prove that its thin pool can safely accept more writes.
func CheckPoolWrite(pool inventory.Resource) error { return checkPoolPressure(pool) }

// PoolAvailableBytes is physical thin data space, separately from EXT4 free
// space and virtual LV limits. It never substitutes an unknown counter with 0.
func PoolAvailableBytes(pool inventory.Resource) (uint64, error) {
	if err := checkPoolPressure(pool); err != nil {
		return 0, err
	}
	total, e1 := number(pool.Details["thinDataTotalBlocks"])
	used, e2 := number(pool.Details["thinDataUsedBlocks"])
	chunk, e3 := number(pool.Details["chunk_size"])
	if e1 != nil || e2 != nil || e3 != nil || used > total || chunk == 0 || total > ^uint64(0)/chunk {
		return 0, errors.New("THIN_DATA_GEOMETRY_UNKNOWN")
	}
	return (total - used) * chunk, nil
}

func checkPoolPressure(pool inventory.Resource) error {
	d := pool.Details
	if pool.ReadState != inventory.Fresh || d["thinStatusState"] != "fresh" {
		return errors.New("THIN_MONITOR_UNKNOWN: 池容量/健康读取未成功，暂停分配")
	}
	if d["thinMode"] != "rw" || d["thinNeedsCheck"] != "-" || d["thinFullPolicy"] != "error_if_no_space" {
		return errors.New("THIN_POOL_UNHEALTHY: 池只读、满池、需要检查或满池策略未核实")
	}
	if d["discards"] == "ignore" || d["thinDiscard"] == "ignore_discard" {
		return errors.New("THIN_DISCARD_DISABLED: 池未启用discard映射回收，暂停分配；请查看池详情的空间与迁移指引，不自动修改")
	}
	if d["discards"] != "passdown" && d["discards"] != "nopassdown" {
		return errors.New("THIN_DISCARD_UNKNOWN: 池映射回收策略尚未核实，暂停分配")
	}
	used, err := number(d["thinDataUsedBlocks"])
	if err != nil {
		return err
	}
	total, err := number(d["thinDataTotalBlocks"])
	if err != nil || used >= total {
		return errors.New("THIN_DATA_FULL: thin数据空间不足")
	}
	chunk, e1 := number(d["chunk_size"])
	size, e2 := blockBytes(pool)
	if e1 != nil || e2 != nil || chunk == 0 || total > math.MaxUint64/chunk || total*chunk != size {
		return errors.New("THIN_DATA_GEOMETRY_UNKNOWN")
	}
	mu, err := number(d["thinMetadataUsedBlocks"])
	if err != nil {
		return err
	}
	mt, err := number(d["thinMetadataTotalBlocks"])
	if err != nil {
		return err
	}
	metadata, e := number(d["lv_metadata_size"])
	if e != nil || mt > math.MaxUint64/4096 || mt*4096 != metadata {
		return errors.New("THIN_METADATA_GEOMETRY_UNKNOWN")
	}
	low, err := number(d["thinMetadataLowWatermark"])
	if err != nil || low == 0 || mu >= mt || mt-mu <= low {
		return errors.New("THIN_METADATA_LOW: thin元数据已触及内核维护余量")
	}
	return nil
}

func checkPoolDeletion(pool inventory.Resource) error {
	d := pool.Details
	if pool.ReadState != inventory.Fresh || d["thinStatusState"] != "fresh" || d["thinNeedsCheck"] != "-" || d["thinMode"] != "rw" && d["thinMode"] != "out_of_data_space" {
		return errors.New("THIN_DELETE_HEALTH_UNKNOWN: 池健康未知、只读或需要修复，暂停删除")
	}
	used, e1 := number(d["thinMetadataUsedBlocks"])
	total, e2 := number(d["thinMetadataTotalBlocks"])
	if e1 != nil || e2 != nil || used >= total {
		return errors.New("THIN_METADATA_FULL: 需先处理元数据，不能承诺删除可恢复池")
	}
	return nil
}
