package inventory

import (
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"sort"
	"strings"
)

func (SystemHost) FileImages() (map[string]filebacking.Image, error) {
	st, _, e := (filebacking.Store{Path: filebacking.RegistryPath}).Load()
	return st.Images, e
}
func (c *Collector) fileImageFacts(s *Snapshot) {
	host, ok := c.host.(interface {
		FileImages() (map[string]filebacking.Image, error)
	})
	if !ok {
		return
	}
	images, e := host.FileImages()
	c.source(s, "file-images", e)
	if e != nil {
		s.ReadState = Stale
		for i := range s.Resources {
			s.Resources[i].ReadState = Stale
			s.Resources[i].Operations = blocked("FILE_IMAGES_UNKNOWN", "文件虚拟磁盘登记未能读取，暂停修改")
		}
		return
	}
	ids := []string{}
	for id := range images {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.Kind == "disk" && strings.HasPrefix(r.Identity.Key, "file-image:") {
			if image, ok := images[strings.TrimPrefix(r.Identity.Key, "file-image:")]; ok {
				r.Details = ensure(r.Details)
				r.Details["imageID"] = image.ID
				r.Details["imageName"] = image.Name
				r.Details["imagePurpose"] = image.Purpose
				r.Details["imagePath"] = image.Path
				r.Details["imageCarrier"] = image.Carrier.ResourceID
			}
		}
		for _, id := range ids {
			image := images[id]
			if r.ID == image.Carrier.ResourceID {
				r.Consumers = append(r.Consumers, Consumer{ID: "app:loopdisk:" + image.ID, Purpose: "文件虚拟磁盘：" + image.Name, Destination: image.Path})
			}
		}
	}
}
