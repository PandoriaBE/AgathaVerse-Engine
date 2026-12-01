package apperror

type Entry struct {
	Code       Code
	Message    string
	HTTPStatus int
}

var catalog = map[Code]string{
	Success: "Sukses", DataNotFound: "Data tidak ditemukan", InvalidParameter: "Parameter tidak valid",
	MissingParameter: "Parameter wajib tidak lengkap", InvalidAnimeID: "ID anime tidak valid", EpisodeNotFound: "Episode tidak ditemukan",
	QualityUnavailable: "Kualitas video tidak tersedia", SubtitleUnavailable: "Subtitle tidak tersedia",
	ExtractorTimeout: "Layanan streaming tidak merespons", ExtractorUnavailable: "Layanan streaming tidak tersedia",
	ExtractorInvalidResponse: "Respons layanan streaming tidak valid", ExtractorFailed: "Proses layanan streaming gagal",
	RedisUnavailable: "Redis tidak tersedia", DatabaseUnavailable: "Database tidak tersedia",
	AuthenticationFailed: "Autentikasi gagal", Forbidden: "Akses ditolak", RateLimited: "Terlalu banyak permintaan",
	InternalError: "Terjadi kesalahan internal server", MetadataTimeout: "Layanan metadata tidak merespons",
	MetadataUnavailable: "Layanan metadata tidak tersedia", MetadataInvalidResponse: "Respons metadata tidak valid",
	UsernameExists: "Username sudah terdaftar", EmailExists: "Email sudah terdaftar",
	LimitExceeded:      "Terlalu banyak percobaan masuk; akun/IP sementara dibatasi selama 15 menit",
	InvalidOldPassword: "Password lama salah",
}

func Lookup(code Code) Entry {
	message, ok := catalog[code]
	if !ok {
		code = InternalError
		message = catalog[code]
	}
	status := 200
	if code == InternalError {
		status = 500
	}
	return Entry{code, message, status}
}
