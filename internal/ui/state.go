package ui

type ViewMode uint8

const (
	ViewBrowse ViewMode = iota
	ViewWatch
)

type NavSection uint8

const (
	NavHome NavSection = iota
	NavSubscriptions
	NavHistory
	NavWatchLater
	NavSearch
	NavOmoi
)

// MediaCard carries the display and playback metadata shared by themes.
type MediaCard struct {
	ID, Platform, Title, Channel, URL, ShortURL                                           string
	Duration                                                                              int
	ThumbURL, Spec, Bitrate, Res, FPS, VCodec, ACodec, Cache, Drops, AVSync, Color, Speed string
	// Origin is where the card came from ("YouTube", "Omoi", or both).
	// Published is YouTube's upload or stream date as it words it ("3 days
	// ago", "Streamed 2 weeks ago"). WatchedAt is the last play in Unix
	// seconds, when the history knows it.
	Origin, Published string
	WatchedAt         int64
}

// ThumbKey returns the canonical thumbnail cache key for this card.
func (c MediaCard) ThumbKey() string {
	if c.ThumbURL != "" {
		return c.ThumbURL
	}
	if c.ID != "" {
		return c.Platform + ":" + c.ID
	}
	return ""
}

type PlaybackState struct {
	Active                   *MediaCard
	Playing                  bool
	PositionSec, DurationSec float64
	VolumePct                int
	Muted, SeekDragging      bool
	// Loop replays the video from the start when it ends. It belongs to the
	// video on screen and goes off when another one starts.
	Loop bool
}

// State belongs to the window thread once Run starts. Update it via Window.Post.
type State struct {
	View                                          ViewMode
	Section, ReturnSection                        NavSection
	Items                                         []MediaCard
	SelectedIdx                                   int
	UpNext                                        []MediaCard
	Playback                                      PlaybackState
	Query                                         *TextInput
	OmniboxOpen, KeysOpen, SettingsOpen, SignedIn bool
	Fullscreen, DebugMode                         bool
	// LightMode plays at most 480p with a smaller stream buffer.
	LightMode bool
	// KeepReplays keeps the video being watched in a disk cache, so a loop or
	// a seek back plays without fetching it again. Off streams every time.
	KeepReplays bool
	// ShareTag adds the "watching with Kirameki" line under a shared link;
	// ShareFromTime starts a shared YouTube link at the current position.
	// ShareCopied is true for a moment after Share copied the link.
	ShareTag, ShareFromTime, ShareCopied bool
	// ThumbsMax fetches the sharpest thumbnail YouTube has (up to 1280 x 720)
	// and keeps half as many decoded, since each takes up to eight times the
	// memory of the standard 480 x 360.
	ThumbsMax bool
	// Loading is true while the list of Section is being fetched.
	Loading                     bool
	AccountName, ActiveTheme    string
	ReducedMotion, HighContrast bool
	HoveredHit, FocusedHit      string
	ScrollY                     float32
	Transition                  *StageTransition
}

type Callbacks struct {
	OnPlay        func(MediaCard)
	OnStop        func()
	OnBack        func()
	OnReturnWatch func()
	OnTogglePause func()
	// OnSeek receives a fraction in [0, 1].
	OnSeek   func(pct float64)
	OnVolume func(pct int)
	OnSearch func(query string)
	OnNav    func(NavSection)
	// OnRefresh reloads section and reads Omoi again instead of using its
	// cached rows.
	OnRefresh     func(NavSection)
	OnSwitchTheme func(id string)
	OnToggleDebug func(on bool)
	OnToggleLight func(on bool)
	OnToggleLoop  func(on bool)
	// OnToggleReplays receives the new KeepReplays.
	OnToggleReplays func(keep bool)
	// OnShareSettings receives ShareTag and ShareFromTime after either changes.
	OnShareSettings func(tag, fromTime bool)
	// OnToggleThumbs receives the new ThumbsMax before the window drops its
	// thumbnails and asks for them again.
	OnToggleThumbs func(max bool)
	OnSignIn       func()
	OnSignOut      func()
	OnStageRect    func(r Rect)
	OnClose        func()
	// OnThumbsMissing receives thumbnail keys a frame drew without, because
	// they were never fetched, failed, or left the bitmap cache.
	OnThumbsMissing func(keys []string)
}
