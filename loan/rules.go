package loan

// RuleBook is the policy table for the loan workflow. Requirements are
// keyed by collection category and transport mode so that adding an
// exhibit or a transport mode only introduces the relevant requirements.
type RuleBook struct {
	categoryMaterials  map[CollectionCategory]MaterialRule
	transportMaterials map[TransportMode]MaterialRule
	categorySigns      map[CollectionCategory]CountersignRule
	transportSigns     map[TransportMode]CountersignRule
}

// MaterialRule declares one document code and why it is required.
type MaterialRule struct {
	Code        string
	Title       string
	ReasonCode  string
	Description string
}

// CountersignRule declares one sign-off code and its responsible approver.
type CountersignRule struct {
	Code        string
	Title       string
	Approver    string
	ReasonCode  string
	Description string
}

// DefaultRuleBook is the production policy table.
func DefaultRuleBook() *RuleBook {
	return &RuleBook{
		categoryMaterials: map[CollectionCategory]MaterialRule{
			CategoryPainting: {
				Code: "mat_painting_condition", Title: "Painting Condition Report",
				ReasonCode: "CAT-PAINTING", Description: "condition report for paintings",
			},
			CategorySculpture: {
				Code: "mat_sculpture_structural", Title: "Structural Stability Report",
				ReasonCode: "CAT-SCULPTURE", Description: "structural assessment for sculpture",
			},
			CategoryTextile: {
				Code: "mat_textile_climate", Title: "Textile Climate Control Plan",
				ReasonCode: "CAT-TEXTILE", Description: "humidity and light plan for textiles",
			},
			CategoryCeramic: {
				Code: "mat_ceramic_fragility", Title: "Ceramic Fragility Assessment",
				ReasonCode: "CAT-CERAMIC", Description: "fragility assessment for ceramics",
			},
			CategoryManuscript: {
				Code: "mat_manuscript_handling", Title: "Manuscript Handling Protocol",
				ReasonCode: "CAT-MANUSCRIPT", Description: "handling protocol for manuscripts",
			},
		},
		transportMaterials: map[TransportMode]MaterialRule{
			TransportLand: {
				Code: "mat_land_route", Title: "Land Route Plan",
				ReasonCode: "TRP-LAND", Description: "route and vehicle plan for ground transport",
			},
			TransportAir: {
				Code: "mat_air_iat", Title: "Air Transport IATA Packing Certificate",
				ReasonCode: "TRP-AIR", Description: "air-freight packing and pressure certification",
			},
			TransportSea: {
				Code: "mat_sea_climate", Title: "Sea Freight Climate Log Plan",
				ReasonCode: "TRP-SEA", Description: "salt-air and climate logging for sea freight",
			},
			TransportCourier: {
				Code: "mat_courier_chain", Title: "Courier Chain-of-Custody Form",
				ReasonCode: "TRP-COURIER", Description: "hand-carry chain of custody",
			},
		},
		categorySigns: map[CollectionCategory]CountersignRule{
			CategoryPainting: {
				Code: "sign_conservator", Title: "Chief Conservator Sign-off",
				Approver: "chief_conservator", ReasonCode: "CAT-PAINTING",
				Description: "conservator approval for paintings",
			},
			CategorySculpture: {
				Code: "sign_engineer", Title: "Mounting Engineer Sign-off",
				Approver: "mounting_engineer", ReasonCode: "CAT-SCULPTURE",
				Description: "engineering approval for sculpture mounts",
			},
			CategoryTextile: {
				Code: "sign_textile_curator", Title: "Textile Curator Sign-off",
				Approver: "textile_curator", ReasonCode: "CAT-TEXTILE",
				Description: "curator approval for textiles",
			},
			CategoryCeramic: {
				Code: "sign_conservator", Title: "Chief Conservator Sign-off",
				Approver: "chief_conservator", ReasonCode: "CAT-CERAMIC",
				Description: "conservator approval for ceramics",
			},
			CategoryManuscript: {
				Code: "sign_archivist", Title: "Archivist Sign-off",
				Approver: "chief_archivist", ReasonCode: "CAT-MANUSCRIPT",
				Description: "archival approval for manuscripts",
			},
		},
		transportSigns: map[TransportMode]CountersignRule{
			TransportLand: {
				Code: "sign_registrar", Title: "Registrar Transport Sign-off",
				Approver: "registrar", ReasonCode: "TRP-LAND",
				Description: "registrar approval for ground transport",
			},
			TransportAir: {
				Code: "sign_air_freight", Title: "Air Freight Coordinator Sign-off",
				Approver: "air_freight_coordinator", ReasonCode: "TRP-AIR",
				Description: "coordinator approval for air freight",
			},
			TransportSea: {
				Code: "sign_sea_freight", Title: "Sea Freight Coordinator Sign-off",
				Approver: "sea_freight_coordinator", ReasonCode: "TRP-SEA",
				Description: "coordinator approval for sea freight",
			},
			TransportCourier: {
				Code: "sign_registrar", Title: "Registrar Transport Sign-off",
				Approver: "registrar", ReasonCode: "TRP-COURIER",
				Description: "registrar approval for hand-carry courier",
			},
		},
	}
}

func (r *RuleBook) knownCategory(c CollectionCategory) bool {
	_, ok := r.categoryMaterials[c]
	return ok
}

func (r *RuleBook) knownTransport(t TransportMode) bool {
	_, ok := r.transportMaterials[t]
	return ok
}
