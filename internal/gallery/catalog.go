package gallery

var permissionCatalog = map[string]Permission{
	PermState: {
		ID: PermState, Label: "Scoped state",
		Description: "Read and write state confined to this instance realm.",
	},
	PermTimer: {
		ID: PermTimer, Label: "Timers",
		Description: "Schedule interval and timeout callbacks inside the sandbox.",
	},
	PermTheme: {
		ID: PermTheme, Label: "Theme tokens",
		Description: "Apply instance-local color and typography tokens.",
	},
	PermClipboard: {
		ID: PermClipboard, Label: "Clipboard",
		Description: "Use the host-mediated clipboard capability.",
	},
	PermNotifications: {
		ID: PermNotifications, Label: "Notifications",
		Description: "Raise non-blocking notices scoped to this gallery item.",
	},
	PermDemo: {
		ID: PermDemo, Label: "Fault demo",
		Description: "Exercise intentional failure paths without touching other items.",
	},
}

func msg(direction, typ, label, permission, description string) MessageSpec {
	return MessageSpec{
		Type: typ, Direction: direction, Label: label,
		Permission: permission, Description: description,
	}
}

func plugin(id, name, tagline, description, accent, icon string, perms []string, messages []MessageSpec, allowed []string) Plugin {
	resolved := make([]Permission, 0, len(perms))
	for _, id := range perms {
		resolved = append(resolved, permissionCatalog[id])
	}
	return Plugin{
		ID: id, Name: name, Tagline: tagline, Description: description,
		Accent: accent, Icon: icon, Entry: "/plugins/" + id + "/index.html",
		Permissions: resolved, Messages: messages,
		DefaultPermissions:     cloneStrings(perms),
		DefaultAllowedMessages: cloneStrings(allowed),
	}
}

func buildCatalog() []Plugin {
	return []Plugin{
		plugin(
			"counter", "Counter Realm", "Per-realm global counter",
			"Click the realm-local counter, then rebuild to prove every sandbox gets a fresh window.",
			"#ffb454", "01",
			[]string{PermState, PermTimer},
			[]MessageSpec{
				msg(DirectionIn, "counter:increment", "+1", PermState, "Increment the local counter."),
				msg(DirectionIn, "counter:reset", "Reset", PermState, "Reset the local counter and stamp a new epoch."),
				msg(DirectionIn, "theme:set", "Set tint", PermTheme, "Change only this realm's accent tint."),
				msg(DirectionOut, "counter:changed", "Counter changed", "", "Report the local counter value."),
				msg(DirectionOut, "plugin:ready", "Ready", "", "Announce the realm boot nonce."),
				msg(DirectionOut, "plugin:error", "Error", "", "Report a caught runtime error."),
			},
			[]string{"counter:increment", "counter:reset", "counter:changed", "plugin:ready", "plugin:error"},
		),
		plugin(
			"theme", "Tint Studio", "Locale-safe theme tokens",
			"A tiny theme editor whose tokens never escape its own opaque origin.",
			"#7dd3fc", "02",
			[]string{PermTheme, PermState},
			[]MessageSpec{
				msg(DirectionIn, "theme:set", "Apply hue", PermTheme, "Apply an instance-local hue."),
				msg(DirectionOut, "theme:changed", "Theme changed", "", "Report the applied hue."),
				msg(DirectionOut, "plugin:ready", "Ready", "", "Announce the realm boot nonce."),
				msg(DirectionOut, "plugin:error", "Error", "", "Report a caught runtime error."),
			},
			[]string{"theme:set", "theme:changed", "plugin:ready", "plugin:error"},
		),
		plugin(
			"pulse", "Pulse Monitor", "Timer capability, one realm",
			"Start a timer and confirm pausing the gallery item stops delivery without losing configuration.",
			"#86efac", "03",
			[]string{PermTimer},
			[]MessageSpec{
				msg(DirectionIn, "pulse:start", "Start", PermTimer, "Start the local pulse."),
				msg(DirectionIn, "pulse:stop", "Stop", PermTimer, "Stop the local pulse."),
				msg(DirectionOut, "pulse:tick", "Tick", "", "Emit a scoped tick."),
				msg(DirectionOut, "pulse:status", "Status", "", "Report timer status."),
				msg(DirectionOut, "plugin:ready", "Ready", "", "Announce the realm boot nonce."),
				msg(DirectionOut, "plugin:error", "Error", "", "Report a caught runtime error."),
			},
			[]string{"pulse:start", "pulse:stop", "pulse:tick", "pulse:status", "plugin:ready", "plugin:error"},
		),
		plugin(
			"notes", "Scoped Notes", "Clipboard and notice capabilities",
			"A note pad that demonstrates least-privilege messaging: only explicitly allowed actions pass the gate.",
			"#c4b5fd", "04",
			[]string{PermState, PermClipboard, PermNotifications},
			[]MessageSpec{
				msg(DirectionIn, "note:add", "Add note", PermState, "Add a note to this realm."),
				msg(DirectionIn, "note:copy", "Copy latest", PermClipboard, "Copy the latest note through the host."),
				msg(DirectionIn, "note:clear", "Clear", PermState, "Clear all notes in this realm."),
				msg(DirectionOut, "note:added", "Note added", "", "Report a new note."),
				msg(DirectionOut, "note:copied", "Copied", "", "Report clipboard success."),
				msg(DirectionOut, "plugin:ready", "Ready", "", "Announce the realm boot nonce."),
				msg(DirectionOut, "plugin:error", "Error", "", "Report a caught runtime error."),
			},
			[]string{"note:add", "note:copy", "note:added", "note:copied", "plugin:ready", "plugin:error"},
		),
		plugin(
			"chaos", "Chaos Cell", "Contained failure laboratory",
			"Throw inside one sandbox and watch every neighbouring gallery item keep running.",
			"#fb7185", "05",
			[]string{PermDemo, PermTimer},
			[]MessageSpec{
				msg(DirectionIn, "chaos:throw", "Throw", PermDemo, "Raise an uncaught error inside only this realm."),
				msg(DirectionIn, "chaos:normal", "Recover", PermDemo, "Return to a healthy local state."),
				msg(DirectionIn, "chaos:loop", "Spin loop", PermTimer, "Start a local heartbeat."),
				msg(DirectionOut, "chaos:state", "State", "", "Report local chaos state."),
				msg(DirectionOut, "plugin:ready", "Ready", "", "Announce the realm boot nonce."),
				msg(DirectionOut, "plugin:error", "Error", "", "Report a caught runtime error."),
			},
			[]string{"chaos:throw", "chaos:normal", "chaos:state", "plugin:ready", "plugin:error"},
		),
	}
}
