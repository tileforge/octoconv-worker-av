package convert

type mediaFile struct {
	Streams  []mediaStream
	Chapters []struct {
		Start string `json:"start_time"`
		End   string `json:"end_time"`
		Tags  map[string]string
	}
	Format struct {
		Name     string `json:"format_name"`
		Duration string
		Tags     map[string]string
	}
	size int64
}

type mediaStream struct {
	Index                   int
	Kind                    string `json:"codec_type"`
	Codec                   string `json:"codec_name"`
	Tag                     string `json:"codec_tag_string"`
	Width, Height, Channels int
	SampleRate              string `json:"sample_rate"`
	ChannelLayout           string `json:"channel_layout"`
	Aspect                  string `json:"sample_aspect_ratio"`
	Start                   string `json:"start_time"`
	Duration                string
	Packets                 string                   `json:"nb_read_packets"`
	Extra                   string                   `json:"extradata_hash"`
	SideData                []struct{ Rotation int } `json:"side_data_list"`
	Disposition             map[string]int
	Tags                    map[string]string
	digest                  string
}

func (s mediaStream) cover() bool { return s.Disposition["attached_pic"] == 1 }
