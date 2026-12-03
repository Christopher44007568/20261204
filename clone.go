package research

func cloneStudy(in *Study) *Study {
	if in == nil {
		return nil
	}
	out := *in
	out.Metadata = cloneMap(in.Metadata)
	return &out
}

func cloneSource(in *Source) *Source {
	if in == nil {
		return nil
	}
	out := *in
	out.Metadata = cloneMap(in.Metadata)
	if in.DeletedAt != nil {
		deletedAt := *in.DeletedAt
		out.DeletedAt = &deletedAt
	}
	return &out
}

func cloneEvidence(in *Evidence) *Evidence {
	if in == nil {
		return nil
	}
	out := *in
	out.SourceIDs = append([]string(nil), in.SourceIDs...)
	out.Sources = cloneSourceSnapshots(in.Sources)
	if in.DeletedAt != nil {
		deletedAt := *in.DeletedAt
		out.DeletedAt = &deletedAt
	}
	return &out
}

func cloneSourceSnapshots(in []SourceSnapshot) []SourceSnapshot {
	if in == nil {
		return nil
	}
	out := make([]SourceSnapshot, len(in))
	for i, source := range in {
		out[i] = source
		out[i].Metadata = cloneMap(source.Metadata)
	}
	return out
}

func cloneConclusion(in *Conclusion) *Conclusion {
	if in == nil {
		return nil
	}
	out := *in
	out.EvidenceIDs = append([]string(nil), in.EvidenceIDs...)
	if in.ConfirmedAt != nil {
		confirmedAt := *in.ConfirmedAt
		out.ConfirmedAt = &confirmedAt
	}
	return &out
}

func cloneBatchRecord(in BatchRecord) BatchRecord {
	out := in
	out.Payload = cloneAnyMap(in.Payload)
	out.Metadata = cloneMap(in.Metadata)
	return out
}

func cloneBatchState(in *BatchState) BatchState {
	out := *in
	if in.CurrentRecord != nil {
		current := cloneBatchRecord(*in.CurrentRecord)
		out.CurrentRecord = &current
	}
	out.Archived = make([]BatchRecord, len(in.Archived))
	for i, record := range in.Archived {
		out.Archived[i] = cloneBatchRecord(record)
	}
	return out
}

func cloneSample(in *ResponseSample) *ResponseSample {
	if in == nil {
		return nil
	}
	out := *in
	out.Payload = cloneAnyMap(in.Payload)
	out.Metadata = cloneMap(in.Metadata)
	return &out
}

func cloneAnyMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}
