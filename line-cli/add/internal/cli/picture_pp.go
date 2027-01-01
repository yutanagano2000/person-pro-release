package cli

// Added by Person Pro (not part of upstream LINE CLI).

// keepPicture remembers the profile picture path that came with a name lookup,
// so chats --details and messages --details can report it without another request.
func (a *App) keepPicture(id, path string) {
	if path == "" || path[0] != '/' || len(path) > 512 {
		return
	}
	if a.pictures == nil {
		a.pictures = make(map[string]string)
	}
	a.pictures[id] = path
}

// pictured adds the remembered picture path to an identity.
func (a *App) pictured(who namedIdentity) namedIdentity {
	who.Picture = a.pictures[who.ID]
	return who
}
