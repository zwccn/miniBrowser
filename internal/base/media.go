package base

// MediaPlayer 是多媒体层占位接口，后续接入 MP3/MP4 软解与音视频同步。
// 当前 hello 闭环不实现，保留可插拔边界。
type MediaPlayer interface {
	Load(src string) error
	Play() error
	Pause()
	Stop()
	Close() error
}

// NoopMediaPlayer 是空的媒体播放器实现，便于当前阶段装配。
type NoopMediaPlayer struct{}

func (NoopMediaPlayer) Load(string) error { return nil }
func (NoopMediaPlayer) Play() error       { return nil }
func (NoopMediaPlayer) Pause()            {}
func (NoopMediaPlayer) Stop()             {}
func (NoopMediaPlayer) Close() error      { return nil }
