package loan

import (
	"sort"
	"time"
)

// planItem groups every source that requires one requirement code.
type planItem struct {
	code     string
	title    string
	approver string
	sources  []Source
}

func sourceFor(e Exhibit, reason, desc string) Source {
	return Source{
		ExhibitID:   e.ID,
		Category:    e.Category,
		ReasonCode:  reason,
		Description: desc,
	}
}

// buildPlans expands the rule book over the surviving exhibits. A code
// produced by several exhibits appears once with several sources, which
// is exactly what makes it a shared requirement.
func (r *RuleBook) buildPlans(exhibits []Exhibit) (map[string]*planItem, map[string]*planItem) {
	materials := map[string]*planItem{}
	signs := map[string]*planItem{}

	add := func(m map[string]*planItem, code, title, approver string, src Source) {
		item, ok := m[code]
		if !ok {
			item = &planItem{code: code, title: title, approver: approver}
			m[code] = item
		}
		item.sources = append(item.sources, src)
	}

	for _, exhibit := range exhibits {
		mat := r.categoryMaterials[exhibit.Category]
		add(materials, mat.Code, mat.Title, "", sourceFor(exhibit, mat.ReasonCode, mat.Description))

		sign := r.categorySigns[exhibit.Category]
		add(signs, sign.Code, sign.Title, sign.Approver, sourceFor(exhibit, sign.ReasonCode, sign.Description))

		for _, mode := range exhibit.Transports {
			tmat := r.transportMaterials[mode]
			src := sourceFor(exhibit, tmat.ReasonCode, tmat.Description)
			src.Transport = mode
			add(materials, tmat.Code, tmat.Title, "", src)

			tsign := r.transportSigns[mode]
			ssrc := sourceFor(exhibit, tsign.ReasonCode, tsign.Description)
			ssrc.Transport = mode
			add(signs, tsign.Code, tsign.Title, tsign.Approver, ssrc)
		}
	}
	return materials, signs
}

// recompute derives materials and countersigns from the surviving
// exhibits. Requirements that still have at least one source survive
// (shared materials are never deleted merely because one exhibit left);
// requirements that no exhibit needs anymore are dropped.
func (r *RuleBook) recompute(exhibits []Exhibit) ([]Material, []Countersign) {
	matPlan, signPlan := r.buildPlans(exhibits)

	materials := make([]Material, 0, len(matPlan))
	for _, item := range matPlan {
		materials = append(materials, Material{
			Code: item.code, Title: item.title, RequiredBy: cloneSources(item.sources),
		})
	}
	sort.Slice(materials, func(i, j int) bool { return materials[i].Code < materials[j].Code })

	signs := make([]Countersign, 0, len(signPlan))
	for _, item := range signPlan {
		signs = append(signs, Countersign{
			Code: item.code, Title: item.title, Approver: item.approver,
			RequiredBy: cloneSources(item.sources),
		})
	}
	sort.Slice(signs, func(i, j int) bool { return signs[i].Code < signs[j].Code })

	return materials, signs
}

func cloneSources(in []Source) []Source {
	out := make([]Source, len(in))
	copy(out, in)
	return out
}

func exhibitIDs(sources []Source) []string {
	seen := map[string]struct{}{}
	ids := make([]string, 0, len(sources))
	for _, src := range sources {
		if _, ok := seen[src.ExhibitID]; ok {
			continue
		}
		seen[src.ExhibitID] = struct{}{}
		ids = append(ids, src.ExhibitID)
	}
	sort.Strings(ids)
	return ids
}

func sourceViews(sources []Source) []SourceView {
	views := make([]SourceView, len(sources))
	for i, src := range sources {
		views[i] = SourceView{
			ExhibitID: src.ExhibitID, Category: string(src.Category),
			Transport: string(src.Transport), ReasonCode: src.ReasonCode,
			Description: src.Description,
		}
	}
	return views
}

// BuildPayload renders a version-addressed structured payload. It is a
// pure projection and never invents default fields.
func BuildPayload(app *Application, now time.Time) Payload {
	mats := make([]MaterialView, 0, len(app.Materials))
	for _, mat := range app.Materials {
		ids := exhibitIDs(mat.RequiredBy)
		mats = append(mats, MaterialView{
			Code: mat.Code, Title: mat.Title, Shared: len(ids) > 1,
			ExhibitIDs: ids, Sources: sourceViews(mat.RequiredBy),
		})
	}
	signs := make([]CountersignView, 0, len(app.Countersigns))
	for _, sign := range app.Countersigns {
		signs = append(signs, CountersignView{
			Code: sign.Code, Title: sign.Title, Approver: sign.Approver,
			ExhibitIDs: exhibitIDs(sign.RequiredBy), Sources: sourceViews(sign.RequiredBy),
		})
	}
	return Payload{
		ApplicationID: app.ID, Version: app.Version, Status: app.Status,
		Exhibits: cloneExhibits(app.Exhibits), Materials: mats,
		Countersigns: signs, GeneratedAt: now.UTC(),
	}
}
