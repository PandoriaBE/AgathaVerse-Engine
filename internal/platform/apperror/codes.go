package apperror

type Code string

const (
	Success                 Code = "00"
	DataNotFound            Code = "DNF"
	InvalidParameter        Code = "IVP"
	MissingParameter        Code = "MFP"
	InvalidAnimeID          Code = "AID"
	EpisodeNotFound         Code = "ENF"
	QualityUnavailable      Code = "QNA"
	SubtitleUnavailable     Code = "SNA"
	ExtractorTimeout           Code = "AC1"
	ExtractorUnavailable       Code = "AC2"
	ExtractorInvalidResponse   Code = "AC3"
	ExtractorFailed            Code = "AC4"
	RedisUnavailable        Code = "RD1"
	DatabaseUnavailable     Code = "DB1"
	AuthenticationFailed    Code = "AUT"
	Forbidden               Code = "FBD"
	RateLimited             Code = "RLM"
	InternalError           Code = "ISE"
	MetadataTimeout         Code = "MP1"
	MetadataUnavailable     Code = "MP2"
	MetadataInvalidResponse Code = "MP3"
	UsernameExists          Code = "USE"
	EmailExists             Code = "EME"
	LimitExceeded           Code = "LMT"
	InvalidOldPassword      Code = "IPW"
)
