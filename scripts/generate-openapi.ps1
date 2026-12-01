$ErrorActionPreference = 'Stop'
# JSON adalah subset YAML 1.2; keluaran dapat dibaca Swagger dan parser OpenAPI.
function Ref([string]$Name) { return @{ '$ref' = "#/components/schemas/$Name" } }
function Str([int]$Max = 200) { return @{ type = 'string'; maxLength = $Max } }
function Num([int]$Min, [int]$Max) { return @{type='integer'; minimum=$Min; maximum=$Max} }
function Obj($Properties, $Required = @()) {
    $result = @{type='object'; additionalProperties=$false; properties=$Properties}
    if ($Required.Count -gt 0) { $result.required = @($Required) }
    return $result
}
function Arr($Items) { return @{type='array'; items=$Items} }
function Envelope($Data) { return Obj @{responseCode=@{type='string';enum=@('00')};responseMessage=@{type='string'};responseData=$Data} @('responseCode','responseMessage','responseData') }
function PageOf($Items) { return Obj @{items=(Arr $Items);page=(Num 1 100000);limit=(Num 1 100);total=(Num 0 1000000);totalPages=(Num 0 100000);totalIsEstimate=@{type='boolean';description='True jika total adalah angka perkiraan (masih ada halaman berikutnya) atau halaman kosong di luar jangkauan (total & totalPages tidak dikirim).'};hasNextPage=@{type='boolean'}} @('items','page','limit','hasNextPage') }
function Example([string]$Code, [string]$Message, $Data = $null) { return @{value=@{responseCode=$Code;responseMessage=$Message;responseData=$Data}} }
$pageProps = @{ page=@{type='integer';minimum=0;maximum=100000;default=1;description='Tidak dikirim atau 0 menggunakan default 1.'};limit=@{type='integer';minimum=0;maximum=100;default=20;description='Tidak dikirim atau 0 menggunakan default 20.'};includeAdult=@{type='boolean';default=$false;description='Sertakan konten 18+ jika true; default false.'} }
$id=@{type='string';pattern='^[1-9][0-9]{0,9}$';maxLength=10;description='ID AniList, bukan ID extractor; maksimum int32.'}
$playProps=@{animeId=$id;episode=(Num 1 100000);quality=@{type='string';enum=@('auto','360p','480p','720p','1080p','1440p','2160p')};subtitle=@{type='string';maxLength=16;pattern='^[a-zA-Z0-9]+$'}}
$schemas = @{
 EmptyRequest=(Obj @{})
 Pagination=(Obj $pageProps)
 SearchRequest=(Obj @{keyword=@{type='string';maxLength=200};country=@{type='string';description='Filter negara asal (JP, KR, CN)'};studios=(Arr (Str 200));status=@{type='string';enum=@('FINISHED','RELEASING','NOT_YET_RELEASED','CANCELLED','HIATUS')};genres=(Arr (Str 100));sort=@{type='string';enum=@('popularity','trending','recent','score');default='popularity';description='Urutan hasil: popularity, trending, recent, score'};year=@{type='integer';minimum=1900;maximum=2100;description='Tahun rilis anime'};season=@{type='string';enum=@('WINTER','SPRING','SUMMER','FALL');description='Musim tayang anime'};page=$pageProps.page;limit=$pageProps.limit;includeAdult=$pageProps.includeAdult})
 DetailRequest=(Obj @{animeId=$id} @('animeId'))
 EpisodesRequest=(Obj @{animeId=$id;page=$pageProps.page;limit=$pageProps.limit;order=@{type='string';enum=@('asc','desc');default='desc';description='Urutan episode: asc (nomor terkecil dulu) atau desc (terbaru dulu); default desc.'}} @('animeId'))
 EpisodeRequest=(Obj @{animeId=$id;episode=(Num 1 100000)} @('animeId','episode'))
 PlaybackRequest=(Obj $playProps @('animeId','episode'))
 HistoryRequest=(Obj @{animeId=$id;page=$pageProps.page;limit=$pageProps.limit;includeAdult=$pageProps.includeAdult})
 HistorySaveRequest=(Obj @{animeId=$id;episode=(Num 1 100000);positionSeconds=(Num 0 86400);durationSeconds=(Num 1 86400)} @('animeId','episode','durationSeconds'))
 BulkSaveHistoryRequest=(Obj @{items=(Arr (Ref 'HistorySaveRequest'))} @('items'))
 DownloadStatusRequest=(Obj @{jobId=@{type='string';format='uuid'}} @('jobId'))
 BookmarkRequest=(Obj @{animeId=$id} @('animeId'))
 Bookmark=(Obj @{animeId=$id;createdAt=@{type='string';format='date-time'}})
 BookmarkStatusResponse=(Obj @{animeId=$id;bookmarked=@{type='boolean'}} @('animeId','bookmarked'))
 StudiosRequest=(Obj @{keyword=@{type='string';maxLength=100};page=$pageProps.page;limit=$pageProps.limit})
 Studio=(Obj @{id=(Num 1 1000000);name=(Str 200);isAnimationStudio=@{type='boolean'};totalAnime=(Num 0 1000000)} @('id','name'))
 AuthSessionRequest=(Obj @{userId=@{type='string';format='uuid'};displayName=@{type='string';maxLength=100}})
 AuthSessionResponse=(Obj @{token=@{type='string'};userId=@{type='string';format='uuid'};displayName=@{type='string'};expiresAt=@{type='string';format='date-time'}} @('token','userId','displayName','expiresAt'))
 RegisterRequest=(Obj @{username=@{type='string';minLength=5;maxLength=30;pattern='^[a-zA-Z0-9_]{5,30}$'};email=@{type='string';format='email'};password=@{type='string';minLength=6;maxLength=100;description='Minimal 6 dan maksimal 100 karakter.'};language=@{type='string';maxLength=10;default='id'};guestUserId=@{type='string';format='uuid'}} @('username','email','password'))
 LoginRequest=(Obj @{identifier=@{type='string';minLength=3;maxLength=255};password=@{type='string';minLength=1;maxLength=100};guestUserId=@{type='string';format='uuid'}} @('identifier','password'))
 AuthAccountResponse=(Obj @{token=@{type='string'};userId=@{type='string';format='uuid'};username=@{type='string'};email=@{type='string'};language=@{type='string'};showAdult=@{type='boolean'};adultConfirmedAt=@{type='string';format='date-time';nullable=$true};displayName=@{type='string'};expiresAt=@{type='string';format='date-time'}} @('token','userId','username','email','displayName','expiresAt'))
 UserProfile=(Obj @{id=@{type='string';format='uuid'};username=@{type='string'};email=@{type='string';format='email'};language=@{type='string'};showAdult=@{type='boolean'};adultConfirmedAt=@{type='string';format='date-time';nullable=$true};isGuest=@{type='boolean'};createdAt=@{type='string';format='date-time'}} @('id','username','email','language','showAdult','createdAt'))
 UpdatePreferencesRequest=(Obj @{showAdult=@{type='boolean';description='Preferensi konten 18+'};language=@{type='string';maxLength=10;description='Kode bahasa antarmuka (id, en)'};confirmAdult=@{type='boolean';description='Konfirmasi usia dewasa 18+ (menyimpan adultConfirmedAt pada akun)'}} @('showAdult'))
 ChangePasswordRequest=(Obj @{oldPassword=@{type='string';minLength=1;maxLength=100};newPassword=@{type='string';minLength=6;maxLength=100;description='Minimal 6 dan maksimal 100 karakter.'}} @('oldPassword','newPassword'))
 ForgotPasswordRequest=(Obj @{email=@{type='string';format='email'}} @('email'))
 ForgotPasswordResponse=(Obj @{sent=@{type='boolean'}} @('sent'))
 ResetPasswordRequest=(Obj @{token=@{type='string';minLength=1;maxLength=255};newPassword=@{type='string';minLength=6;maxLength=100;description='Minimal 6 dan maksimal 100 karakter.'}} @('token','newPassword'))
 SuccessResponse=(Obj @{success=@{type='boolean'}} @('success'))
 MediaRelation=(Obj @{type=@{type='string';description='Tipe media (MANGA, NOVEL, ANIME)'};id=@{type='integer';description='ID karya terkait'};title=@{type='string';description='Judul karya terkait'};role=@{type='string';description='Jenis relasi (ADAPTATION, SOURCE, SIDE_STORY, dll)'};coverImage=(Str 2048);format=(Str 50);status=(Str 50);totalEpisodes=(Num 0 100000);totalChapters=(Num 0 100000)} @('type','id','title'))
 Anime=(Obj @{animeId=$id;title=(Str);alternativeTitles=(Arr (Str));description=@{type='string'};coverImage=(Str 2048);banner=(Str 2048);genres=(Arr (Str));status=(Str);totalEpisodes=(Num 0 100000);duration=(Num 0 1000);averageScore=(Num 0 100);popularity=(Num 0 2147483647);season=(Str);year=(Num 0 9999);studios=(Arr (Str));format=(Str);isAdult=@{type='boolean';description='True jika anime merupakan konten dewasa 18+'};isBookmarked=@{type='boolean';description='True jika anime ada di Daftar Saya pengguna terautentikasi'};relations=(Arr (Ref 'MediaRelation'))})
 Episode=(Obj @{animeId=$id;episode=(Num 1 100000);title=(Str 1000);thumbnail=(Str 2048);site=(Str);externalUrl=(Str 2048);durationSeconds=(Num 0 86400);airedAt=(Str 50)})
 History=(Obj @{animeId=$id;episode=(Num 1 100000);positionSeconds=(Num 0 86400);durationSeconds=(Num 1 86400);updatedAt=@{type='string';format='date-time'}})
 Stream=(Obj @{url=(Str 4096);quality=(Str 16);expiresAt=@{type='string';format='date-time'}})
 Subtitle=(Obj @{language=(Str 16);url=(Str 4096)})
 DownloadJob=(Obj @{jobId=@{type='string';format='uuid'};status=@{type='string';enum=@('queued','running','completed','failed','cancelled')};animeId=$id;episode=(Num 1 100000)})
 Novel=(Obj @{novelId=$id;title=(Str);alternativeTitles=(Arr (Str));description=@{type='string'};coverImage=(Str 2048);banner=(Str 2048);genres=(Arr (Str));status=(Str);totalChapters=(Num 0 100000);averageScore=(Num 0 100);popularity=(Num 0 2147483647);year=(Num 0 9999);authors=(Arr (Str));format=(Str);country=@{type='string';description='Kode negara asal: CN, KR, JP, US'};isAdult=@{type='boolean'};relations=(Arr (Ref 'MediaRelation'))})
 NovelChapter=(Obj @{novelId=$id;chapterNumber=(Num 1 100000);title=(Str 500);language=@{type='string';enum=@('id','en')};releaseDate=@{type='string'}} @('novelId','chapterNumber','title','language'))
 ChapterContent=(Obj @{novelId=$id;chapterNumber=(Num 1 100000);title=(Str 500);language=@{type='string';enum=@('id','en')};paragraphs=(Arr (Str 10000))} @('novelId','chapterNumber','title','language','paragraphs'))
 NovelSearchRequest=(Obj @{keyword=@{type='string';maxLength=200};format=@{type='string';enum=@('NOVEL','MANGA','MANHWA','MANHUA','WEB_NOVEL','LIGHT_NOVEL')};formats=(Arr (Str 50));genres=(Arr (Str 100));status=@{type='string';enum=@('FINISHED','RELEASING','NOT_YET_RELEASED','CANCELLED','HIATUS')};authors=(Arr (Str 200));country=@{type='string';enum=@('JP','CN','KR','US','TW')};sort=@{type='string';enum=@('popularity','trending','recent','score')};page=$pageProps.page;limit=$pageProps.limit;includeAdult=$pageProps.includeAdult})
 NovelDetailRequest=(Obj @{novelId=$id} @('novelId'))
 NovelChaptersRequest=(Obj @{novelId=$id;page=$pageProps.page;limit=$pageProps.limit;language=@{type='string';enum=@('id','en')};order=@{type='string';enum=@('asc','desc')}} @('novelId'))
 NovelReadRequest=(Obj @{novelId=$id;chapterNumber=(Num 1 100000);language=@{type='string';enum=@('id','en')}} @('novelId','chapterNumber'))
 NovelChapterBatchItem=(Obj @{chapterNumber=(Num 1 100000);title=(Str 500);paragraphs=(Arr (Str 10000))} @('chapterNumber','title','paragraphs'))
 NovelChapterSaveRequest=(Obj @{novelId=$id;chapterNumber=(Num 1 100000);language=@{type='string';enum=@('id','en')};title=(Str 500);paragraphs=(Arr (Str 10000))} @('novelId','chapterNumber','language','title','paragraphs'))
 NovelChapterBulkSaveRequest=(Obj @{novelId=$id;language=@{type='string';enum=@('id','en')};chapters=(Arr (Ref 'NovelChapterBatchItem'))} @('novelId','language','chapters'))
 NovelHistory=(Obj @{novelId=$id;chapterNumber=(Num 1 100000);progress=@{type='number';minimum=0;maximum=1};updatedAt=@{type='string';format='date-time'}})
 NovelBookmark=(Obj @{novelId=$id;createdAt=@{type='string';format='date-time'}})
 NovelBookmarkStatus=(Obj @{novelId=$id;bookmarked=@{type='boolean'}})
 NovelHistoryListRequest=(Obj @{novelId=$id;page=$pageProps.page;limit=$pageProps.limit;includeAdult=$pageProps.includeAdult})
 NovelHistorySaveRequest=(Obj @{novelId=$id;chapterNumber=(Num 1 100000);progress=@{type='number';minimum=0;maximum=1}} @('novelId','chapterNumber'))
 NovelHistoryBulkSaveRequest=(Obj @{items=(Arr (Ref 'NovelHistorySaveRequest'))} @('items'))
 NovelBookmarkRequest=(Obj @{novelId=$id} @('novelId'))
 MoviegatHistory=(Obj @{movieId=$id;mediaType=@{type='string';enum=@('movie','tv')};season=(Num 0 1000);episode=(Num 0 100000);positionSeconds=(Num 0 86400);durationSeconds=(Num 1 86400);updatedAt=@{type='string';format='date-time'}})
 MoviegatBookmark=(Obj @{movieId=$id;mediaType=@{type='string';enum=@('movie','tv')};createdAt=@{type='string';format='date-time'}})
 MoviegatBookmarkStatus=(Obj @{movieId=$id;bookmarked=@{type='boolean'}})
 MoviegatHistoryListRequest=(Obj @{movieId=$id;page=$pageProps.page;limit=$pageProps.limit;includeAdult=$pageProps.includeAdult})
 MoviegatHistorySaveRequest=(Obj @{movieId=$id;mediaType=@{type='string';enum=@('movie','tv')};season=(Num 0 1000);episode=(Num 0 100000);positionSeconds=(Num 0 86400);durationSeconds=(Num 1 86400)} @('movieId','durationSeconds'))
 MoviegatHistoryBulkSaveRequest=(Obj @{items=(Arr (Ref 'MoviegatHistorySaveRequest'))} @('items'))
 MoviegatBookmarkRequest=(Obj @{movieId=$id;mediaType=@{type='string';enum=@('movie','tv')}} @('movieId'))
 Movie=(Obj @{movieId=$id;title=(Str);alternativeTitles=(Arr (Str));description=@{type='string'};coverImage=(Str 2048);banner=(Str 2048);genres=(Arr (Str));status=(Str);durationMinutes=(Num 0 1000);averageScore=(Num 0 100);popularity=(Num 0 2147483647);year=(Num 0 9999);studios=(Arr (Str));format=(Str);country=@{type='string';description='Kode negara asal: JP, KR, CN, US'};isAdult=@{type='boolean'};relations=(Arr (Ref 'MediaRelation'))})
 MovieSearchRequest=(Obj @{keyword=@{type='string';maxLength=200};genres=(Arr (Str 100));status=@{type='string';enum=@('FINISHED','RELEASING','NOT_YET_RELEASED','CANCELLED','HIATUS')};studios=(Arr (Str 200));page=$pageProps.page;limit=$pageProps.limit;includeAdult=$pageProps.includeAdult})
 MovieDetailRequest=(Obj @{movieId=$id} @('movieId'))
 MoviePlaybackRequest=(Obj @{movieId=$id;quality=@{type='string';enum=@('auto','144p','240p','360p','480p','540p','720p','800p','1080p','1440p','2160p')};subtitle=@{type='string';maxLength=16}} @('movieId'))
 Moviegat=(Obj @{movieId=$id;mediaType=@{type='string';enum=@('movie','tv')};imdbId=(Str 32);title=(Str);originalTitle=(Str);alternativeTitles=(Arr (Str));description=@{type='string'};coverImage=(Str 2048);banner=(Str 2048);genres=(Arr (Str));status=(Str);releaseDate=(Str 32);durationMinutes=(Num 0 1000);totalSeasons=(Num 0 1000);totalEpisodes=(Num 0 100000);averageScore=(Num 0 100);popularity=(Num 0 2147483647);year=(Num 0 9999);studios=(Arr (Str));countries=(Arr (Str 10));country=(Str 10);originalLanguage=(Str 10);trailerUrl=(Str 2048);hasStream=@{type='boolean'};streamStatus=@{type='string';enum=@('ready','on_demand','unavailable')};isAdult=@{type='boolean'}})
 MoviegatEpisode=(Obj @{movieId=$id;season=(Num 1 1000);episode=(Num 1 10000);title=(Str 500);description=@{type='string'};thumbnail=(Str 2048);durationMinutes=(Num 0 1000);airedAt=(Str 32);hasStream=@{type='boolean'};streamStatus=@{type='string';enum=@('ready','on_demand','unavailable')}})
 MoviegatSearchRequest=(Obj @{keyword=@{type='string';maxLength=200};mediaType=@{type='string';enum=@('movie','tv')};region=@{type='string';enum=@('id','asia','global','kdrama')};country=@{type='string';maxLength=10};genres=(Arr (Str 100));year=(Num 1900 2100);sort=@{type='string';enum=@('popularity','trending','recent','score');default='popularity'};page=$pageProps.page;limit=$pageProps.limit;includeAdult=$pageProps.includeAdult})
 MoviegatDetailRequest=(Obj @{movieId=$id;mediaType=@{type='string';enum=@('movie','tv')}} @('movieId'))
 MoviegatEpisodesRequest=(Obj @{movieId=$id;season=(Num 1 1000)} @('movieId'))
 MoviegatPlaybackRequest=(Obj @{movieId=$id;mediaType=@{type='string';enum=@('movie','tv')};season=(Num 1 1000);episode=(Num 1 10000);quality=@{type='string';enum=@('auto','144p','240p','360p','480p','540p','720p','800p','1080p','1440p','2160p')};subtitle=@{type='string';maxLength=16}} @('movieId'))
 MoviegatQualitySource=(Obj @{url=(Str 4096);referer=(Str 1024);audio=(Str 4096)} @('url'))
 MoviegatSubtitleInput=(Obj @{language=(Str 32);url=(Str 4096);referer=(Str 1024)} @('url'))
 MoviegatStreamSaveRequest=(Obj @{movieId=$id;mediaType=@{type='string';enum=@('movie','tv')};season=(Num 1 1000);episode=(Num 1 10000);streamUrl=(Str 4096);quality=@{type='string';enum=@('144p','240p','360p','480p','540p','720p','800p','1080p','1440p','2160p')};qualities=@{type='object';additionalProperties=(Ref 'MoviegatQualitySource')};subtitles=(Arr (Ref 'MoviegatSubtitleInput'));referer=(Str 1024);expiresAt=@{type='string';format='date-time'}} @('movieId','streamUrl'))
 HeroFeaturedRequest=(Obj @{category=@{type='string';enum=@('anime','movie','kdrama','novel')};limit=@{type='integer';minimum=1;maximum=20;default=5}} @('category'))
 HeroMeta=(Obj @{cutoutUrl=(Str 4096);cutoutWidth=(Num 0 10000);cutoutHeight=(Num 0 10000);dominantColor=(Str 32);qualityScore=@{type='number';minimum=0;maximum=1}} @('cutoutUrl','cutoutWidth','cutoutHeight','dominantColor','qualityScore'))
 HeroFeaturedResponse=(Obj @{category=@{type='string';enum=@('anime','movie','kdrama','novel')};items=(Arr @{type='object';description='Item standar kategori (/trending) dengan tambahan object hero; coverImage dan banner asli tidak diubah.'})} @('category','items'))
 AdminStatsRangeRequest=(Obj @{days=(Num 1 90);limit=(Num 1 100)})
 ErrorResponse=(Envelope @{type='object';nullable=$true;enum=@($null);description='Selalu null saat gagal.'})
}
$schemas.ErrorResponse.properties.responseCode.enum=@('DNF','IVP','MFP','AID','ENF','QNA','SNA','AC1','AC2','AC3','AC4','RD1','DB1','AUT','FBD','RLM','ISE','MP1','MP2','MP3','USE','EME','LMT','IPW')
$operations = @(
 @('search','Cari anime','SearchRequest',(PageOf (Ref 'Anime')),$false,'Metadata AniList; pagination aman.','MP2','Layanan metadata tidak tersedia'),
 @('detail','Detail anime','DetailRequest',(Ref 'Anime'),$false,'Detail metadata berdasarkan ID AniList.','MP2','Layanan metadata tidak tersedia'),
 @('episodes','Daftar episode','EpisodesRequest',(PageOf (Ref 'Episode')),$false,'Hanya streamingEpisodes yang memiliki nomor episode eksplisit; daftar tidak dijamin lengkap.','MP2','Layanan metadata tidak tersedia'),
 @('episode/detail','Detail episode','EpisodeRequest',(Ref 'Episode'),$false,'ENF bila episode tidak terdapat pada metadata streamingEpisodes.','MP2','Layanan metadata tidak tersedia'),
 @('trending','Anime trending','Pagination',(PageOf (Ref 'Anime')),$false,'Urutan TRENDING_DESC AniList.','MP2','Layanan metadata tidak tersedia'),
 @('recent','Anime berdasarkan tanggal mulai terbaru','Pagination',(PageOf (Ref 'Anime')),$false,'Urutan START_DATE_DESC termasuk judul mendatang; bukan feed episode baru.','MP2','Layanan metadata tidak tersedia'),
 @('stream','Informasi playback','PlaybackRequest',(Ref 'Stream'),$false,'Default AC2; belum ada provider playback berizin dengan kontrak mesin.','AC2','Layanan extractor tidak tersedia'),
 @('qualities','Daftar kualitas','PlaybackRequest',(Arr @{type='string'}),$false,'Default QNA; tidak mengarang kualitas.','AC2','Layanan extractor tidak tersedia'),
 @('subtitles','Daftar subtitle','PlaybackRequest',(Arr (Ref 'Subtitle')),$false,'Default SNA; tidak mengarang subtitle.','AC2','Layanan extractor tidak tersedia'),
 @('download','Meminta download berizin','PlaybackRequest',(Ref 'DownloadJob'),$true,'Default FBD; belum ada provider yang memberi hak distribusi.','AC2','Layanan extractor tidak tersedia'),
 @('download/status','Status download milik pengguna','DownloadStatusRequest',(Ref 'DownloadJob'),$true,'DNF jika job tidak ada atau milik pengguna lain.','DB1','Database tidak tersedia'),
 @('history','Riwayat tontonan','HistoryRequest',(PageOf (Ref 'History')),$true,'Hanya data pemilik token, diurutkan updatedAt terbaru. Jika animeId diisi, mengembalikan progres episode judul tersebut.','DB1','Database tidak tersedia'),
 @('history/save','Simpan riwayat dan progres','HistorySaveRequest',@{nullable=$true},$true,'Upsert atomik; positionSeconds wajib <= durationSeconds.','DB1','Database tidak tersedia'),
 @('history/bulk-save','Simpan banyak riwayat sekaligus','BulkSaveHistoryRequest',@{type='object';properties=@{saved=@{type='boolean'};count=@{type='integer'}}},$true,'Menyimpan banyak entri riwayat sekaligus secara atomik.','DB1','Database tidak tersedia'),
 @('history/delete','Hapus riwayat dan progres','DetailRequest',@{nullable=$true},$true,'Hapus seluruh riwayat/progres anime milik token; idempotent.','DB1','Database tidak tersedia'),
 @('genres','Daftar genre anime','Pagination',(Arr (Str 100)),$false,'Mengambil daftar genre standar anime.','MP2','Layanan metadata tidak tersedia'),
 @('studios','Daftar studio anime','StudiosRequest',(PageOf (Ref 'Studio')),$false,'Mengambil daftar studio anime dengan pencarian keyword dan paginasi.','MP2','Layanan metadata tidak tersedia'),
 @('bookmark/add','Tambah Daftar Saya','BookmarkRequest',@{nullable=$true},$true,'Menambahkan anime ke Daftar Saya milik user.','DB1','Database tidak tersedia'),
 @('bookmark/delete','Hapus Daftar Saya','BookmarkRequest',@{nullable=$true},$true,'Menghapus anime dari Daftar Saya milik user.','DB1','Database tidak tersedia'),
 @('bookmark/list','Daftar Saya','Pagination',(PageOf (Ref 'Bookmark')),$true,'Mengambil daftar anime yang di-bookmark milik user.','DB1','Database tidak tersedia'),
 @('bookmark/status','Status simpan anime','BookmarkRequest',(Ref 'BookmarkStatusResponse'),$true,'Mengecek apakah anime tertentu ada di Daftar Saya pengguna.','DB1','Database tidak tersedia'),
 @('auth/session','Sesi pengguna baru / guest','AuthSessionRequest',(Ref 'AuthSessionResponse'),$false,'Membuat sesi pengguna atau tamu dan menerbitkan Bearer token 30 hari.','DB1','Database tidak tersedia'),
 @('auth/register','Pendaftaran akun pengguna baru','RegisterRequest',(Ref 'AuthAccountResponse'),$false,'Mendaftarkan akun pengguna baru ke tbl_user (password 6-100 karakter) dan menerbitkan token sesi 30 hari. Galat duplikasi: USE (username) / EME (email).','DB1','Database tidak tersedia'),
 @('auth/login','Login pengguna dengan username atau email','LoginRequest',(Ref 'AuthAccountResponse'),$false,'Autentikasi 1 form dengan username atau email dan menerbitkan token sesi 30 hari. Dibatasi 5 gagal/15 menit per akun dan 20 gagal/15 menit per IP (LMT), membaca X-Forwarded-For dari TRUSTED_PROXIES.','LMT','Terlalu banyak percobaan masuk; akun/IP sementara dibatasi selama 15 menit'),
 @('auth/logout','Logout pengguna','EmptyRequest',@{type='object';properties=@{loggedOut=@{type='boolean'}}},$true,'Keluar dan merevokasi token sesi seketika ke revoked_tokens.','AUT','Autentikasi gagal'),
 @('auth/me','Profil akun pengguna','EmptyRequest',(Ref 'UserProfile'),$true,'Mendapatkan profil akun pengguna yang sedang login termasuk showAdult dan adultConfirmedAt.','AUT','Autentikasi gagal'),
 @('auth/preferences','Perbarui preferensi pengguna','UpdatePreferencesRequest',(Ref 'UserProfile'),$true,'Memperbarui preferensi akun pengguna (showAdult, language, dan confirmAdult untuk mencatat adultConfirmedAt).','AUT','Autentikasi gagal'),
 @('auth/change-password','Ganti password pengguna','ChangePasswordRequest',(Ref 'AuthAccountResponse'),$true,'Mengganti password akun (6-100 karakter), otomatis membatalkan seluruh token lama di perangkat lain, dan menerbitkan token sesi baru. Password lama salah mengembalikan IPW; token tidak sah mengembalikan AUT.','IPW','Password lama salah'),
 @('auth/forgot-password','Permintaan reset password','ForgotPasswordRequest',(Ref 'ForgotPasswordResponse'),$false,'Meminta tautan reset password (https://anime.pandoria.web.id/reset-password?token=..., berlaku 1 jam) via email SMTP. Blind success ({sent: true}); dibatasi 3 permintaan per jam per email dan 10 per jam per IP (RLM).','RLM','Terlalu banyak permintaan'),
 @('auth/reset-password','Reset password dengan token','ResetPasswordRequest',(Ref 'AuthAccountResponse'),$false,'Mereset password (6-100 karakter) menggunakan token sekali pakai (berlaku 1 jam), membatalkan seluruh sesi lama, dan menerbitkan token sesi 30 hari baru.','AUT','Autentikasi gagal'),
 @('novel/search','Cari novel','NovelSearchRequest',(PageOf (Ref 'Novel')),$false,'Pencarian novel dari AniList GraphQL.','MP2','Layanan metadata tidak tersedia'),
 @('novel/trending','Novel trending','Pagination',(PageOf (Ref 'Novel')),$false,'Daftar novel trending terpopuler.','MP2','Layanan metadata tidak tersedia'),
 @('novel/recent','Novel terbaru','Pagination',(PageOf (Ref 'Novel')),$false,'Daftar novel terbaru.','MP2','Layanan metadata tidak tersedia'),
 @('novel/detail','Detail novel','NovelDetailRequest',(Ref 'Novel'),$false,'Detail metadata novel dan relasi anime/manga.','MP2','Layanan metadata tidak tersedia'),
 @('novel/chapters','Daftar bab novel','NovelChaptersRequest',(Arr (Ref 'NovelChapter')),$false,'Daftar bab/chapter yang tersedia.','MP2','Layanan metadata tidak tersedia'),
 @('novel/chapter/read','Baca isi bab novel','NovelReadRequest',(Ref 'ChapterContent'),$false,'Isi paragraf bab lengkap dalam Bahasa Indonesia (id) atau Bahasa Inggris (en).','MP2','Layanan metadata tidak tersedia'),
 @('novel/chapter/save','Simpan teks bab novel','NovelChapterSaveRequest',@{type='object';description='Status penyimpanan bab.'},$true,'Simpan atau perbarui teks bab novel di database PostgreSQL (membutuhkan Bearer token).','DB1','Database tidak tersedia'),
 @('novel/chapter/bulk-save','Simpan massal bab novel','NovelChapterBulkSaveRequest',@{type='object';description='Status penyimpanan massal bab.'},$true,'Simpan banyak bab novel sekaligus (maks 500 bab per request, membutuhkan Bearer token).','DB1','Database tidak tersedia'),
 @('novel/genres','Daftar genre novel','Pagination',(Arr (Str)),$false,'Daftar genre resmi AniList yang didukung filter novel/search.','MP2','Layanan metadata tidak tersedia'),
 @('novel/history','Riwayat baca novel','NovelHistoryListRequest',(PageOf (Ref 'NovelHistory')),$true,'Riwayat baca novel pengguna (kirim novelId untuk progres per bab, ikuti includeAdult).','DB1','Database tidak tersedia'),
 @('novel/history/save','Simpan progres baca novel','NovelHistorySaveRequest',@{nullable=$true;type='object'},$true,'Simpan posisi bab & progres gulir (0..1) baca novel pengguna.','DB1','Database tidak tersedia'),
 @('novel/history/bulk-save','Simpan massal progres baca novel','NovelHistoryBulkSaveRequest',@{nullable=$true;type='object'},$true,'Migrasi/simpan banyak riwayat baca novel sekaligus dari tamu saat login.','DB1','Database tidak tersedia'),
 @('novel/history/delete','Hapus riwayat baca novel','NovelDetailRequest',@{nullable=$true;type='object'},$true,'Hapus riwayat baca satu judul novel pengguna.','DB1','Database tidak tersedia'),
 @('novel/bookmark/add','Tambah novel ke Daftar Saya','NovelBookmarkRequest',@{nullable=$true;type='object'},$true,'Tambahkan novel ke Daftar Saya pengguna.','DB1','Database tidak tersedia'),
 @('novel/bookmark/delete','Hapus novel dari Daftar Saya','NovelBookmarkRequest',@{nullable=$true;type='object'},$true,'Hapus novel dari Daftar Saya pengguna.','DB1','Database tidak tersedia'),
 @('novel/bookmark/list','Daftar Saya novel','Pagination',(PageOf (Ref 'NovelBookmark')),$true,'Daftar novel tersimpan pengguna (mengikuti includeAdult).','DB1','Database tidak tersedia'),
 @('novel/bookmark/status','Status tersimpan novel','NovelBookmarkRequest',(Ref 'NovelBookmarkStatus'),$true,'Cek apakah sebuah novel sudah tersimpan di Daftar Saya pengguna.','DB1','Database tidak tersedia'),
 @('movie/search','Cari film / movie','MovieSearchRequest',(PageOf (Ref 'Movie')),$false,'Pencarian film dari database dan katalog luar.','MP2','Layanan metadata tidak tersedia'),
 @('movie/trending','Film trending','Pagination',(PageOf (Ref 'Movie')),$false,'Daftar film paling populer saat ini.','MP2','Layanan metadata tidak tersedia'),
 @('movie/recent','Film terbaru','Pagination',(PageOf (Ref 'Movie')),$false,'Daftar film yang baru rilis.','MP2','Layanan metadata tidak tersedia'),
 @('movie/detail','Detail film','MovieDetailRequest',(Ref 'Movie'),$false,'Detail metadata film, sinopsis, dan relasi.','MP2','Layanan metadata tidak tersedia'),
 @('movie/stream','Streaming film','MoviePlaybackRequest',(Ref 'Stream'),$false,'Streaming video film HLS (.m3u8) langsung putar dengan pemutar HTML5 bawaan.','AC2','Layanan streaming tidak tersedia'),
 @('movie/qualities','Daftar kualitas film','MoviePlaybackRequest',(Arr @{type='string'}),$false,'Daftar resolusi streaming film yang tersedia (1080p, 720p, 480p, 360p).','AC2','Layanan streaming tidak tersedia'),
 @('movie/subtitles','Daftar subtitle film','MoviePlaybackRequest',(Arr (Ref 'Subtitle')),$false,'Daftar track subtitle film (Bahasa Indonesia & English terjamin).','AC2','Layanan streaming tidak tersedia'),
 @('moviegat/search','Cari film live-action (Indonesia/Asia/Global)','MoviegatSearchRequest',(PageOf (Ref 'Moviegat')),$false,'Katalog film non-anime TMDB berbahasa Indonesia dengan filter region (id/asia/global), country, genres, year, dan sort. Poster/banner terbungkus /images/moviegat/:id/:asset.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/indonesia','Daftar film Indonesia populer','Pagination',(PageOf (Ref 'Moviegat')),$false,'Shortcut katalog film Indonesia (region=id) dari TMDB.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/asia','Daftar film Asia populer','Pagination',(PageOf (Ref 'Moviegat')),$false,'Shortcut katalog film Asia (ID/KR/JP/CN/HK/TW/TH/PH/VN/MY/SG/IN) dari TMDB.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/global','Daftar film Global populer','Pagination',(PageOf (Ref 'Moviegat')),$false,'Shortcut katalog film Global dari TMDB.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/kdrama','Daftar K-Drama populer','Pagination',(PageOf (Ref 'Moviegat')),$false,'Shortcut katalog K-Drama (mediaType=tv, region=kdrama / KR) dari TMDB TV API.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/series','Cari & filter serial TV / Drama (K-Drama, Asia, Indonesia, Global)','MoviegatSearchRequest',(PageOf (Ref 'Moviegat')),$false,'Katalog serial TV & drama (mediaType=tv) dari TMDB dengan filter keyword, region (kdrama/id/asia/global), country, genres, year, dan sort.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/episodes','Daftar episode serial TV / K-Drama per season','MoviegatEpisodesRequest',(Arr (Ref 'MoviegatEpisode')),$false,'Daftar episode untuk sebuah series TMDB berdasarkan movieId dan season (default 1), termasuk status hasStream per episode dan thumbnail terbungkus /images/moviegat-ep/:id/:season/:ep.jpg.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/trending','Film live-action trending mingguan','Pagination',(PageOf (Ref 'Moviegat')),$false,'Daftar film live-action paling trending minggu ini dari TMDB.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/recent','Film live-action rilis terbaru','Pagination',(PageOf (Ref 'Moviegat')),$false,'Daftar film live-action yang baru rilis dari TMDB.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/genres','Daftar genre film live-action','Pagination',(Arr (Str 100)),$false,'Daftar genre film live-action berbahasa Indonesia dari TMDB.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/detail','Detail film atau serial TV / K-Drama','MoviegatDetailRequest',(Ref 'Moviegat'),$false,'Metadata lengkap film (mediaType=movie) atau serial TV/K-Drama (mediaType=tv): sinopsis Indonesia, imdbId, runtime, totalSeasons/totalEpisodes, countries, trailerUrl YouTube, dan status hasStream.','MP2','Layanan metadata tidak tersedia'),
 @('moviegat/stream','Streaming film atau episode serial TV / K-Drama','MoviegatPlaybackRequest',(Ref 'Stream'),$false,'URL streaming terbungkus token terenkripsi /stream/proxy?t=... (kirim mediaType=tv + season + episode untuk serial/K-Drama; DNF jika belum tersedia).','DNF','Data tidak ditemukan'),
 @('moviegat/qualities','Daftar kualitas film atau episode serial TV / K-Drama','MoviegatPlaybackRequest',(Arr @{type='string'}),$false,'Daftar resolusi streaming yang tersimpan (mis. 1080p, 720p, 480p).','DNF','Data tidak ditemukan'),
 @('moviegat/subtitles','Subtitle Indonesia film atau episode serial TV / K-Drama','MoviegatPlaybackRequest',(Arr (Ref 'Subtitle')),$false,'Subtitle Bahasa Indonesia terbungkus /stream/subtitle?t=... (cache permanen DB -> custom -> OpenSubtitles v3 ind asli -> auto-translate eng; mendukung mediaType=tv + season + episode).','SNA','Subtitle tidak tersedia'),
 @('moviegat/stream/save','Simpan sumber stream film / episode serial (Admin)','MoviegatStreamSaveRequest',@{type='object';properties=@{saved=@{type='boolean'};movieId=$id;mediaType=@{type='string'};season=@{type='integer'};episode=@{type='integer'}}},$true,'Simpan/update URL HLS/MP4 per kualitas dan opsional subtitle custom (kirim mediaType=tv + season + episode untuk serial/K-Drama; wajib Authorization: Bearer + header X-Admin-Key).','DB1','Database tidak tersedia'),
 @('moviegat/history','Riwayat tontonan film & serial','MoviegatHistoryListRequest',(PageOf (Ref 'MoviegatHistory')),$true,'Riwayat tontonan film/serial pengguna (kirim movieId untuk progres per season/episode, ikuti includeAdult).','DB1','Database tidak tersedia'),
 @('moviegat/history/save','Simpan progres tontonan film & serial','MoviegatHistorySaveRequest',@{nullable=$true;type='object'},$true,'Simpan progres tontonan film/serial pengguna dalam detik.','DB1','Database tidak tersedia'),
 @('moviegat/history/bulk-save','Simpan massal progres tontonan film & serial','MoviegatHistoryBulkSaveRequest',@{nullable=$true;type='object'},$true,'Migrasi/simpan banyak riwayat tontonan film/serial sekaligus.','DB1','Database tidak tersedia'),
 @('moviegat/history/delete','Hapus riwayat tontonan film & serial','MoviegatDetailRequest',@{nullable=$true;type='object'},$true,'Hapus riwayat tontonan satu judul film/serial pengguna.','DB1','Database tidak tersedia'),
 @('moviegat/bookmark/add','Tambah film/serial ke Daftar Saya','MoviegatBookmarkRequest',@{nullable=$true;type='object'},$true,'Tambahkan film/serial ke Daftar Saya pengguna.','DB1','Database tidak tersedia'),
 @('moviegat/bookmark/delete','Hapus film/serial dari Daftar Saya','MoviegatBookmarkRequest',@{nullable=$true;type='object'},$true,'Hapus film/serial dari Daftar Saya pengguna.','DB1','Database tidak tersedia'),
 @('moviegat/bookmark/list','Daftar Saya film & serial','Pagination',(PageOf (Ref 'MoviegatBookmark')),$true,'Daftar film/serial tersimpan pengguna (mengikuti includeAdult).','DB1','Database tidak tersedia'),
 @('moviegat/bookmark/status','Status tersimpan film/serial','MoviegatBookmarkRequest',(Ref 'MoviegatBookmarkStatus'),$true,'Cek apakah sebuah film/serial sudah tersimpan di Daftar Saya pengguna.','DB1','Database tidak tersedia'),
 @('hero/featured','Hero carousel 3D terkurasi per kategori','HeroFeaturedRequest',(Ref 'HeroFeaturedResponse'),$false,'Memilih hingga limit (default 5) item berurutan dari Trending -> Popular -> Recent (maks 30 kandidat) yang lolos skor cutout 3D (eligible=true & score>=0.48) tanpa mengubah coverImage/banner asli. Di-cache 3 jam dengan singleflight + background refresh; fail-open items=[] jika service cutout tidak tersedia.','IVP','Parameter tidak valid'),
 @('admin/stats/users','Statistik pengguna unik (Admin)','Pagination',@{type='object';description='Statistik DAU/WAU/MAU (Redis HyperLogLog, deduplikasi otomatis) & user terdaftar tanpa akun testing, dipisah web vs apk serta guest vs registered. Wajib header X-Admin-Key.'},$false,'Endpoint admin untuk memantau jumlah pengguna nyata (DAU/WAU/MAU, web vs apk, guest vs registered) tanpa mengubah FE.','DB1','Database tidak tersedia'),
 @('admin/stats/overview','Ringkasan traffic, pertumbuhan user, negara, OS & kesehatan provider (Admin)','AdminStatsRangeRequest',@{type='object';description='Agregat harian PostgreSQL (retensi 90 hari): userGrowth, peakHoursWib, countries (CF-IPCountry), osBreakdown, dan providerHealth (successRatePct, avgLatencyMs, DNF/errors). Wajib header X-Admin-Key.'},$false,'Endpoint admin untuk memantau pertumbuhan user baru, jam sibuk WIB, negara (CF-IPCountry), breakdown OS/browser, serta success rate & latency tiap provider.','DB1','Database tidak tersedia'),
 @('admin/stats/content','Analitik demand konten DNF, top search, top plays & kualitas (Admin)','AdminStatsRangeRequest',@{type='object';description='Agregat harian PostgreSQL (retensi 90 hari): topDnf, topSearch, topZeroSearch, topPlays, topViews, dan qualityDistribution. Wajib header X-Admin-Key.'},$false,'Endpoint admin untuk memantau film/anime/series/novel yang paling sering DNF, keyword pencarian terpopuler & hasil kosong, konten paling banyak ditonton/dibuka, dan distribusi kualitas video.','DB1','Database tidak tersedia')
)
$paths=@{}
foreach($op in $operations) {
    $name,$summary,$request,$data,$private,$description,$providerCode,$providerMessage = $op
    $successData = switch ($name) {
        'detail' { @{animeId='20';title='Naruto';alternativeTitles=@();description='';coverImage='';banner='';genres=@();status='FINISHED';totalEpisodes=220;averageScore=79;popularity=0;season='FALL';year=2002;studios=@();format='TV'} }
        'episode/detail' { @{animeId='20';episode=1;title='Episode 1';thumbnail='';site='';externalUrl='https://example.org/episode'} }
        'stream' { @{url='https://example.org/licensed.mp4';quality='720p'} }
        'qualities' { ,@('720p') }
        'subtitles' { ,@(@{language='id';url='https://example.org/licensed.vtt'}) }
        'download' { @{jobId='11111111-1111-4111-8111-111111111111';status='queued';animeId='20';episode=1} }
        'download/status' { @{jobId='11111111-1111-4111-8111-111111111111';status='completed';animeId='20';episode=1} }
        'history/save' { $null }
        'history/bulk-save' { @{saved=$true;count=1} }
        'history/delete' { $null }
        'genres' { ,@('Action','Adventure','Comedy') }
        'studios' { @{items=@(@{id=569;name='MAPPA';isAnimationStudio=$true;totalAnime=500});page=1;limit=20;hasNextPage=$false} }
        'bookmark/add' { $null }
        'bookmark/delete' { $null }
        'bookmark/status' { @{animeId='151807';bookmarked=$true} }
        'auth/session' { @{token='token';userId='11111111-1111-4111-8111-111111111111';displayName='Guest';expiresAt='2026-12-19T00:00:00Z'} }
        'auth/register' { @{token='token';userId='11111111-1111-4111-8111-111111111111';username='user1';email='user1@example.com';language='id';displayName='user1';expiresAt='2026-12-19T00:00:00Z'} }
        'auth/login' { @{token='token';userId='11111111-1111-4111-8111-111111111111';username='user1';email='user1@example.com';language='id';displayName='user1';expiresAt='2026-12-19T00:00:00Z'} }
        'auth/logout' { @{loggedOut=$true} }
        'auth/me' { @{id='11111111-1111-4111-8111-111111111111';username='user1';email='user1@example.com';language='id';showAdult=$false;isGuest=$false;createdAt='2026-11-25T00:00:00Z'} }
        'auth/preferences' { @{id='11111111-1111-4111-8111-111111111111';username='user1';email='user1@example.com';language='id';showAdult=$true;isGuest=$false;createdAt='2026-11-25T00:00:00Z'} }
        'auth/change-password' { @{token='token';userId='11111111-1111-4111-8111-111111111111';username='user1';email='user1@example.com';language='id';showAdult=$false;displayName='user1';expiresAt='2026-12-19T00:00:00Z'} }
        'auth/forgot-password' { @{sent=$true} }
        'auth/reset-password' { @{token='token';userId='11111111-1111-4111-8111-111111111111';username='user1';email='user1@example.com';language='id';showAdult=$false;displayName='user1';expiresAt='2026-12-19T00:00:00Z'} }
        'novel/detail' { @{novelId='100';title='Solo Leveling (Novel)';alternativeTitles=@();description='';coverImage='';banner='';genres=@();status='FINISHED';totalChapters=270;averageScore=85;popularity=50000;year=2018;authors=@('Chugong');format='NOVEL';isAdult=$false;relations=@()} }
        'novel/chapters' { ,@(@{novelId='100';chapterNumber=1;title='Bab 1';language='id'}) }
        'novel/chapter/read' { @{novelId='100';chapterNumber=1;title='Bab 1';language='id';paragraphs=@('Paragraf satu.')} }
        'novel/chapter/save' { @{saved=$true;novelId='10001';chapterNumber=377;language='id'} }
        'novel/chapter/bulk-save' { @{saved=$true;novelId='10001';language='id';count=1} }
        'novel/genres' { ,@('Action','Adventure','Comedy','Drama','Fantasy','Romance') }
        'novel/history/save' { $null }
        'novel/history/bulk-save' { $null }
        'novel/history/delete' { $null }
        'novel/bookmark/add' { $null }
        'novel/bookmark/delete' { $null }
        'novel/bookmark/status' { @{novelId='10002';bookmarked=$true} }
        'moviegat/history/save' { $null }
        'moviegat/history/bulk-save' { $null }
        'moviegat/history/delete' { $null }
        'moviegat/bookmark/add' { $null }
        'moviegat/bookmark/delete' { $null }
        'moviegat/bookmark/status' { @{movieId='496243';bookmarked=$true} }
        'movie/detail' { @{movieId='199';title='Spirited Away';alternativeTitles=@();description='';coverImage='';banner='';genres=@();status='FINISHED';durationMinutes=125;averageScore=88;popularity=200000;year=2001;studios=@('Studio Ghibli');format='MOVIE';country='JP';isAdult=$false;relations=@()} }
        'movie/stream' { @{url='https://agstudio.web.id/stream/proxy?url=https%3A%2F%2Fexample.org%2Fmovie.m3u8';quality='1080p'} }
        'movie/qualities' { ,@('1080p','720p','480p') }
        'movie/subtitles' { ,@(@{language='Indonesian';url='https://agstudio.web.id/stream/subtitle?lang=id'},@{language='English';url='https://agstudio.web.id/stream/subtitle?lang=en'}) }
        'moviegat/genres' { ,@('Aksi','Drama','Horor','Komedi') }
        'moviegat/episodes' { ,@(@{movieId='279246';season=1;episode=1;title='Episode 1';description='';thumbnail='https://pandoria.web.id/images/moviegat-ep/279246/1/1.jpg';durationMinutes=60;airedAt='2026-11-03';hasStream=$false;streamStatus='unavailable'}) }
        'moviegat/detail' { @{movieId='496243';imdbId='tt6751668';title='Parasite';originalTitle='기생충';alternativeTitles=@('기생충');description='Keluarga miskin menyusup ke rumah keluarga kaya.';coverImage='https://pandoria.web.id/images/moviegat/496243/cover.jpg';banner='https://pandoria.web.id/images/moviegat/496243/banner.jpg';genres=@('Drama','Cerita Seru');status='RELEASED';releaseDate='2019-05-30';durationMinutes=133;averageScore=85;popularity=120;year=2019;studios=@('Barunson E&A');countries=@('KR');country='KR';originalLanguage='ko';trailerUrl='https://www.youtube.com/watch?v=5xH0HfJHsaY';hasStream=$true;streamStatus='ready';isAdult=$false} }
        'moviegat/stream' { @{url='https://pandoria.web.id/stream/proxy?t=opaque';quality='1080p';expiresAt='2026-12-19T00:00:00Z'} }
        'moviegat/qualities' { ,@('1080p','720p','480p') }
        'moviegat/subtitles' { ,@(@{language='Indonesian';url='https://pandoria.web.id/stream/subtitle?t=opaque'}) }
        'moviegat/stream/save' { @{saved=$true;movieId='496243'} }
        'hero/featured' { @{category='anime';items=@(@{animeId='151807';title='Solo Leveling';coverImage='https://pandoria.web.id/images/anime/151807/cover.jpg';banner='https://pandoria.web.id/images/anime/151807/banner.jpg';hero=@{cutoutUrl='https://pandoria.web.id/cutout/sample.webp';cutoutWidth=406;cutoutHeight=490;dominantColor='#7C5025';qualityScore=0.939}})} }
        default { @{items=@();page=1;limit=20;total=0;totalPages=0;totalIsEstimate=$false;hasNextPage=$false} }
    }
    $operation=@{
        operationId=($name -replace '/','_');summary=$summary
        description="$description HTTP 200 dapat berarti business/dependency error; periksa responseCode. Semua parameter bisnis hanya JSON body; query/path/header bisnis ditolak. Contoh sukses streaming/download hanya bentuk kontrak untuk adapter berizin di masa depan, bukan klaim kemampuan default."
        requestBody=@{required=$true;content=@{'application/json'=@{schema=(Ref $request)}}}
        responses=@{
            '200'=@{description='Sukses atau error aplikasi yang ditangani.';content=@{'application/json'=@{schema=@{oneOf=@((Envelope $data),(Ref 'ErrorResponse'))};examples=@{success=(Example '00' 'Sukses' $successData);businessError=(Example 'IVP' 'Parameter tidak valid');providerError=(Example $providerCode $providerMessage)}}}}
            '500'=@{description='Hanya kerusakan internal Go.';content=@{'application/json'=@{schema=(Ref 'ErrorResponse');examples=@{internalError=(Example 'ISE' 'Terjadi kesalahan internal server')}}}}
        }
    }
    if($private){$operation.security=@(@{bearerAuth=@()})}else{$operation.security=@()}
    $pathKey = if ($name -match '^(novel|moviegat|movie|auth|hero|admin)/') { "/api/v1/$name" } else { "/api/v1/anime/$name" }
    $paths[$pathKey]=@{post=$operation}
}
$paths["/stream/proxy"] = @{
    get = @{
        summary = "HLS Video Stream & Chunk Proxy"
        description = "Proxy transparan untuk pemutaran video streaming HLS (.m3u8) dan potongan segment video (.ts). Dilengkapi pemutar HTML5 otomatis jika dibuka langsung di browser."
        parameters = @(
            @{ name='url'; in='query'; required=$true; schema=@{type='string'}; description='URL target upstream m3u8 atau ts' },
            @{ name='raw'; in='query'; required=$false; schema=@{type='boolean'}; description='Set true untuk memaksa respons raw m3u8' },
            @{ name='sub'; in='query'; required=$false; schema=@{type='string'}; description='URL file WebVTT subtitle' }
        )
        responses = @{
            '200' = @{ description = 'File manifest m3u8, chunk video ts, atau halaman HTML5 player.' }
            '400' = @{ description = 'Parameter url tidak valid.' }
            '502' = @{ description = 'Gagal menghubungi upstream server.' }
        }
    }
}
$paths["/stream/subtitle"] = @{
    get = @{
        summary = "WebVTT Subtitle Proxy & Translator"
        description = "Menyediakan file subtitle WebVTT Bahasa Indonesia otomatis dengan sinkronisasi waktu frame-perfect."
        parameters = @(
            @{ name='url'; in='query'; required=$true; schema=@{type='string'}; description='URL file WebVTT sumber' },
            @{ name='lang'; in='query'; required=$false; schema=@{type='string'; default='id'}; description='Kode bahasa target (default: id)' }
        )
        responses = @{
            '200' = @{ description = 'File subtitle WebVTT.' }
            '400' = @{ description = 'Parameter url tidak valid.' }
            '502' = @{ description = 'Gagal mengunduh subtitle sumber.' }
        }
    }
}
$paths["/health/live"] = @{
    get = @{
        summary = "Liveness Probe"
        description = "Memeriksa status operasional service."
        responses = @{
            '200' = @{ description = 'Service aktif.'; content = @{ 'application/json' = @{ schema = @{ type = 'object' } } } }
        }
    }
}
$servers = @(
    @{ url = 'https://pandoria.web.id'; description = 'Production (Pandoria)' },
    @{ url = 'https://agstudio.web.id'; description = 'Production Legacy (VPS)' },
    @{ url = 'http://localhost:8080'; description = 'Local Development' },
    @{ url = '/'; description = 'Current Origin (Relative)' }
)
$doc=@{openapi='3.0.3';info=@{title='micro_anime';version='1.0.0';description='Backend anime. POST JSON statis, tepat tiga root response. 200 bukan jaminan sukses. Lihat README untuk batas provider dan katalog error.'};servers=$servers;paths=$paths;components=@{schemas=$schemas;securitySchemes=@{bearerAuth=@{type='http';scheme='bearer';description='Token HMAC UUID.expiry.signature; diterbitkan administrator dengan cmd/token.'}}}}
$json=$doc | ConvertTo-Json -Depth 100
$target=Join-Path $PSScriptRoot '../api/openapi.yaml'
[System.IO.File]::WriteAllText($target,$json,[System.Text.UTF8Encoding]::new($false))
Write-Output "OpenAPI generated: $target"
