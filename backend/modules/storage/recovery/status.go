package recovery

// Persist only display data, never owner sessions, plans or command input.
// A cached record is explicitly unknown and cannot authorize compile/execute.
func (s *Service) retainStatus(current Status) Status {
	if s.cache == nil {
		return current
	}
	var previous struct {
		Version int    `json:"version"`
		Status  Status `json:"status"`
	}
	raw, e := s.cache.Load(&previous)
	if e != nil || raw != nil && (previous.Version != 1 || len(previous.Status.Sources) > 256 || len(previous.Status.Points) > 8192) {
		current.Partial = true
		current.Reason = "RECOVERY_HISTORY_UNAVAILABLE: 上次显示记录尚未核实，原文件保留"
		return current
	}
	if current.Partial {
		for _, old := range previous.Status.Sources {
			index := -1
			for i, source := range current.Sources {
				if source.Owner == old.Owner && source.ID == old.ID {
					index = i
					break
				}
			}
			if index >= 0 && current.Sources[index].Reason == "" {
				continue
			}
			if index < 0 {
				old.Reason = "RECOVERY_SOURCE_UNKNOWN: 所属模块尚未读取，保留上次记录"
				current.Sources = append(current.Sources, old)
			}
			for _, point := range previous.Status.Points {
				if point.Owner != old.Owner || point.SourceID != old.ID {
					continue
				}
				found := false
				for _, actual := range current.Points {
					if actual.Owner == point.Owner && actual.SourceID == point.SourceID && actual.ID == point.ID {
						found = true
						break
					}
				}
				if !found {
					point.State = "unknown"
					point.Reason = "上次记录；需重新读取所属模块后才能操作"
					current.Points = append(current.Points, point)
				}
			}
		}
	}
	if len(current.Sources) > 256 || len(current.Points) > 8192 {
		current.Partial = true
		current.Reason = "RECOVERY_HISTORY_LIMIT: 显示记录超过保存上限，原记录保留"
		return current
	}
	previous.Version = 1
	previous.Status = current
	if _, e = s.cache.Save(previous, raw); e != nil {
		current.Partial = true
		current.Reason = "RECOVERY_HISTORY_NOT_SAVED: 本次显示记录未保存，原记录保留"
	}
	return current
}
