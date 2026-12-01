package novel

import (
	"micro_anime/internal/domain"
	"strings"
)

type KnownChapter struct {
	TitleID   string
	TitleEN   string
	ContentID []string
	ContentEN []string
}

type CatalogNovel struct {
	Novel          domain.Novel
	ChapterTitles  []string
	OpeningContent []string
	KnownChapters  map[int]KnownChapter
}

var webNovelsCatalog = map[string]CatalogNovel{
	"10001": {
		Novel: domain.Novel{
			NovelID:           "10001",
			Title:             "Star Rank Hunter",
			AlternativeTitles: []string{"星级猎人", "Xing Ji Lie Ren"},
			Description:       "The universe. This infinite field of stars is the dream of every Hunter. For the Hunters who run amidst the stars, the only limit they truly have is the universe. When Cillin obtains a strange nano-bio chip by accident, he begins his journey into this endless field of stars with his companion Wheeze.",
			CoverImage:        "https://images.unsplash.com/photo-1451187580459-43490279c0fa?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1506703719100-a0f3a48c0f86?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Sci-Fi", "Action", "Adventure", "Space", "Mecha", "Mystery"},
			Status:            "FINISHED",
			TotalChapters:     428,
			AverageScore:      88,
			Popularity:        95000,
			Year:              2014,
			Authors:           []string{"Chen Ci Lan Tiao", "陈词懒调"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
			Relations: []domain.MediaRelation{
				{Type: "NOVEL", ID: 10001, Title: "Superstars of Tomorrow", Role: "SAME_AUTHOR"},
			},
		},
		ChapterTitles: []string{
			"Shadow Hunter",
			"Guinea Pig",
			"Change",
			"Genya's Secret",
			"The Chip's Ability",
			"Underground Market",
			"Special Assessment",
			"Interstellar Journey",
			"Vanguard Regiment",
			"Wheeze the Cat",
		},
		OpeningContent: []string{
			"Planet Seven of Sector B.",
			"The atmosphere on Planet Seven was as gray and suffocating as ever.",
			"On a tall, dilapidated watchtower, a youth around eighteen years old sat quietly on the rusty iron railing, leaning against a weathered steel girder. His gaze peered through the smog toward the distant ruined city.",
			"His name was Cillin. In this desolate fringe world where law and order were distant rumors, he was known by a small circle as a 'Shadow Hunter.'",
			"Suddenly, an unusual fluctuation caught his attention. In the dark alley below, a mechanical sound vibrated faintly.",
			"A strange gray cat with emerald eyes poked its head out from the debris, looking straight at Cillin.",
			"'Wheeze?' Cillin murmured, his eyes narrowing as he sensed the mysterious nano-biological chip in his body pulsing with unprecedented warmth.",
		},
		KnownChapters: map[int]KnownChapter{
			1: {
				TitleID: "Bab 1: Pemburu Bayangan",
				TitleEN: "Chapter 1: Shadow Hunter",
				ContentEN: []string{
					"Planet Seven of Sector B.",
					"The atmosphere on Planet Seven was as gray and suffocating as ever.",
					"On a tall, dilapidated watchtower, a youth around eighteen years old sat quietly on the rusty iron railing, leaning against a weathered steel girder. His gaze peered through the smog toward the distant ruined city.",
					"His name was Cillin. In this desolate fringe world where law and order were distant rumors, he was known by a small circle as a 'Shadow Hunter.'",
					"Suddenly, an unusual fluctuation caught his attention. In the dark alley below, a mechanical sound vibrated faintly.",
					"A strange gray cat with emerald eyes poked its head out from the debris, looking straight at Cillin.",
					"'Wheeze?' Cillin murmured, his eyes narrowing as he sensed the mysterious nano-biological chip in his body pulsing with unprecedented warmth.",
				},
				ContentID: []string{
					"Planet Tujuh di Sektor B.",
					"Suasana di Planet Tujuh kelabu dan menyesakkan seperti biasanya.",
					"Di atas menara pengawas tua yang bobrok, seorang pemuda berusia sekitar delapan belas tahun duduk tenang di pagar besi berkarat, bersandar pada gelagar baja yang lapuk. Pandangannya menatap menembus kabut asap ke arah kota reruntuhan yang jauh.",
					"Namanya adalah Cillin. Di dunia pinggiran yang terpencil ini, tempat hukum dan ketertiban hanyalah rumor belaka, dia dikenal oleh kalangan tertentu sebagai 'Pemburu Bayangan.'",
					"Tiba-tiba, fluktuasi yang tidak biasa menarik perhatiannya. Di gang gelap di bawah, suara mekanis bergetar pelan.",
					"Seekor kucing abu-abu aneh dengan mata zamrud menjulurkan kepalanya keluar dari puing-puing, menatap lurus ke arah Cillin.",
					"'Wheeze?' Cillin bergumam, matanya menyipit saat dia merasakan chip nano-biologis misterius di tubuhnya berdenyut dengan kehangatan yang belum pernah terjadi sebelumnya.",
				},
			},
			376: {
				TitleID: "Bab 376: Peluru \"Air\" (1)",
				TitleEN: "Chapter 376: \"Water\" Bullet (1)",
				ContentID: []string{
					"Para peserta ujian terlihat jauh lebih tenang setelah tes keempat selesai. Dan mengapa tidak? Mereka sudah sampai sejauh ini. Yang perlu mereka lakukan hanyalah melewati wawancara.",
					"Wawancara adalah tahap di mana seorang instruktur memilih sendiri siswa yang ingin mereka ajar. Bagi banyak orang, ini adalah salah satu tahapan tes seleksi yang paling penting karena ini adalah tahap di mana mereka mengajukan banding kepada instruktur ideal mereka dengan harapan dapat dipilih oleh mereka.",
				},
				ContentEN: []string{
					"The examinees looked a lot more relaxed after the fourth test was over. And why not? They had made it this far. All they needed to do now was pass the interview.",
					"The interview was the stage where an instructor hand-picked the students they wished to teach. For many people, it was one of the most crucial stages of the selection test because this was the stage where they appealed to their ideal instructor in hopes of being chosen by them.",
				},
			},
			377: {
				TitleID: "Bab 377: Hantu Putih (1)",
				TitleEN: "Chapter 377: White Ghost (1)",
				ContentID: []string{
					"Ketika kelompok Cillin kembali ke markas Pasukan Kesebelas di Sektor Z, mereka menemukan bahwa Mo Heng hampir selesai membangun pesawat tempurnya.",
					"Orang tua itu senang melihat mereka karena dia harus meninggalkan beberapa desainnya karena kekurangan bahan, dan sebagian dari sumber daya yang mereka bawa kembali sesuai dengan kebutuhannya.",
					"Sekarang dia bisa membangun semua yang dia ingin bangun.",
				},
				ContentEN: []string{
					"When Cillin's group returned to the Eleventh Squad's base at Sector Z, they found that Mo Heng had almost finished building his spaceplane.",
					"The old man was glad to see them because he had to abandon some of his designs due to lack of materials, and some of the resources they brought back happened to fit his needs.",
					"Now he could build everything he had wanted to build.",
				},
			},
		},
	},
	"10002": {
		Novel: domain.Novel{
			NovelID:           "10002",
			Title:             "Lord of the Mysteries",
			AlternativeTitles: []string{"诡秘之主", "Gui Mi Zhi Zhu"},
			Description:       "With the rising tide of steam power and machinery, who can come close to being a Beyonder? Shrouded in the fog of history and darkness, who is the whispering murmur in our ears? Waking up in a world of tarot cards, steampunk airships, and Victorian mysteries, Zhou Mingrui embarks on the path of the Fool.",
			CoverImage:        "https://images.unsplash.com/photo-1518709268805-4e9042af9f23?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1514539079130-25950c84af65?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Mystery", "Fantasy", "Steampunk", "Supernatural", "Psychological"},
			Status:            "FINISHED",
			TotalChapters:     1432,
			AverageScore:      94,
			Popularity:        180000,
			Year:              2018,
			Authors:           []string{"Cuttlefish That Loves Diving", "爱潜水的乌贼"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"Crimson",
			"Situation",
			"Melissa",
			"Divination",
			"The Tarot Club",
		},
		OpeningContent: []string{
			"Pain. Horrible pain racked his skull.",
			"Zhou Mingrui slowly regained consciousness amidst the throbbing ache inside his head.",
			"A crimson moonlight poured through the window, illuminating a vintage Victorian study lined with bizarre occult books.",
			"Looking into the cracked mirror, he saw a pale face that did not belong to him.",
		},
	},
	"10003": {
		Novel: domain.Novel{
			NovelID:           "10003",
			Title:             "Reverend Insanity",
			AlternativeTitles: []string{"蛊真人", "Gu Zhen Ren"},
			Description:       "Humans are clever, Gu are the essence of heaven and earth. A story of a demonic villain who reincarnates 500 years back in time with the Spring Autumn Cicada, relentlessly pursuing eternal life through scheming, ambition, and ruthless cultivation.",
			CoverImage:        "https://images.unsplash.com/photo-1534447677768-be436bb09401?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1509198397868-475647b2a1e5?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "Adventure", "Fantasy", "Martial Arts", "Psychological"},
			Status:            "FINISHED",
			TotalChapters:     2334,
			AverageScore:      92,
			Popularity:        140000,
			Year:              2012,
			Authors:           []string{"Gu Zhen Ren", "蛊真人"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"The Demon Reincarnates",
			"Spring Autumn Cicada",
			"Gu Yue Village",
			"Awakening Ceremony",
			"Primeval Essence",
		},
		OpeningContent: []string{
			"On the border of the Southern Border, five hundred years of blood and slaughter culminated in this moment.",
			"Fang Yuan activated the Spring Autumn Cicada as the righteous sects closed in on him.",
			"When his eyes reopened, he was standing in the academy courtyard of Qing Mao Mountain, exactly as he was five hundred years ago.",
		},
	},
	"10004": {
		Novel: domain.Novel{
			NovelID:           "10004",
			Title:             "Coiling Dragon",
			AlternativeTitles: []string{"盘龙", "Pan Long"},
			Description:       "Empires rise and fall on the Yulan Continent. Linley Baruch, a young scion of the once-legendary Dragonblood Warrior clan, discovers a ring that changes his fate, striving to reclaim the glory of his ancestors and ascend to the Divine Planes.",
			CoverImage:        "https://images.unsplash.com/photo-1579783900882-c0d3dad7b119?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1518709268805-4e9042af9f23?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "Adventure", "Fantasy", "Martial Arts", "Xianxia"},
			Status:            "FINISHED",
			TotalChapters:     840,
			AverageScore:      86,
			Popularity:        110000,
			Year:              2008,
			Authors:           []string{"I Eat Tomatoes", "我吃西红柿"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"The Baruch Clan",
			"The Coiling Dragon Ring",
			"Grandpa Doehring",
			"Ernst Institute",
		},
		KnownChapters: map[int]KnownChapter{
			1: {
				TitleID: "Bab 1: Klan Baruch",
				TitleEN: "Chapter 1: The Baruch Clan",
				ContentID: []string{
					"Kota Wushan. Di bawah terbitnya fajar pagi, seorang bocah laki-laki bernama Linley berlatih keras di bawah pohon ek kuno.",
					"Kejayaan para Ksatria Berdarah Naga telah memudar ditelan zaman, tetapi darah kebanggaan itu masih mengalir hangat di dalam pembuluh darahnya.",
				},
				ContentEN: []string{
					"Town of Wushan. In early morning light, the young boy Linley was training diligently under the ancient oak tree.",
					"The glory of the Dragonblood Warriors had faded into antiquity, but the blood still flowed in his veins.",
				},
			},
		},
	},
	"10005": {
		Novel: domain.Novel{
			NovelID:           "10005",
			Title:             "The King's Avatar",
			AlternativeTitles: []string{"全职高手", "Quan Zhi Gao Shou"},
			Description:       "In the online game Glory, Ye Xiu is regarded as a textbook and a top-tier pro-player. Forced to leave his professional team Excellent Era, he finds work as an internet cafe night-shift manager, embarking on his return to the summit.",
			CoverImage:        "https://images.unsplash.com/photo-1542751371-adc38448a05e?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1511512578047-dfb367046420?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "eSports", "Comedy", "Gaming"},
			Status:            "FINISHED",
			TotalChapters:     1728,
			AverageScore:      91,
			Popularity:        130000,
			Year:              2011,
			Authors:           []string{"Butterfly Blue", "蝴蝶蓝"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"The Banished Battle God",
			"Happy Internet Cafe",
			"Lord Grim",
			"Midnight Cat Monster",
		},
		KnownChapters: map[int]KnownChapter{
			1: {
				TitleID: "Bab 1: Dewa Pertempuran yang Terasingkan",
				TitleEN: "Chapter 1: The Banished Battle God",
				ContentID: []string{
					"\"Tanda tangani di sini.\" Dokumen itu didorong ke hadapan Ye Xiu.",
					"Di markas klub Excellent Era, suasana begitu dingin. Ye Xiu menyerahkan kartu akun legendarisnya 'One Autumn Leaf' tanpa ragu.",
					"Keluar ke dalam salju musim dingin di kota Hangzhou, dia melangkah masuk ke Kafe Internet Happy di seberang jalan.",
				},
				ContentEN: []string{
					"\"Sign here.\" The document was pushed in front of Ye Xiu.",
					"Inside the Excellent Era club headquarters, the atmosphere was freezing cold. Ye Xiu handed over his legendary account card 'One Autumn Leaf' without hesitation.",
					"Walking out into the winter snow of Hangzhou, he stepped into the warm lights of Happy Internet Cafe across the street.",
				},
			},
		},
	},
	"10006": {
		Novel: domain.Novel{
			NovelID:           "10006",
			Title:             "Release That Witch",
			AlternativeTitles: []string{"放开那个女巫", "Fang Kai Na Ge Nü Wu"},
			Description:       "A mechanical engineer transmigrates to a medieval world as Prince Roland. He uses science, engineering, and the magical powers of rescued witches to spark an unprecedented industrial revolution.",
			CoverImage:        "https://images.unsplash.com/photo-1514539079130-25950c84af65?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1469474968028-56623f02e42e?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Fantasy", "Sci-Fi", "Kingdom Building", "Magic"},
			Status:            "FINISHED",
			TotalChapters:     1498,
			AverageScore:      89,
			Popularity:        125000,
			Year:              2016,
			Authors:           []string{"Er Mu", "二目"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"The Execution Ground",
			"Witch Anna",
			"A New Dawn",
		},
		KnownChapters: map[int]KnownChapter{
			1: {
				TitleID: "Bab 1: Tempat Eksekusi",
				TitleEN: "Chapter 1: The Execution Ground",
				ContentID: []string{
					"Cheng Yan membuka matanya dan mendapati dirinya duduk di kursi batu dingin di atas panggung eksekusi Kota Perbatasan.",
					"Di bawah panggung, seorang gadis muda dengan mata hijau zamrud terikat di tiang gantungan, menunggu keputusan hukuman mati sebagai 'penyihir'.",
					"Sebagai Pangeran Roland yang baru dibangkitkan, dia berteriak lantang: \"Hentikan eksekusi!\"",
				},
				ContentEN: []string{
					"Cheng Yan opened his eyes to find himself sitting on a cold stone throne overlooking the execution platform of Border Town.",
					"Below the platform, a young girl with emerald green eyes was tied to the gallows, awaiting death for the crime of being a 'witch'.",
					"As the newly reincarnated Prince Roland, he raised his hand and commanded: \"Halt the execution!\"",
				},
			},
		},
	},
	"10007": {
		Novel: domain.Novel{
			NovelID:           "10007",
			Title:             "Omniscient Reader's Viewpoint",
			AlternativeTitles: []string{"전지적 독자 시점", "ORV"},
			Description:       "An ordinary office worker Kim Dokja was the sole reader of the web novel 'Three Ways to Survive in a Ruined World'. When the novel becomes reality, his knowledge of the ending is the only key to surviving the apocalypse.",
			CoverImage:        "https://images.unsplash.com/photo-1578632767115-351597cf2477?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1509198397868-475647b2a1e5?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "Fantasy", "Apocalypse", "Psychological"},
			Status:            "FINISHED",
			TotalChapters:     551,
			AverageScore:      95,
			Popularity:        220000,
			Year:              2018,
			Authors:           []string{"sing N song", "싱숑"},
			Format:            "WEB_NOVEL",
			Country:           "KR",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"Starting the Paid Service",
			"Protagonist",
			"First Scenario",
		},
		KnownChapters: map[int]KnownChapter{
			1: {
				TitleID: "Bab 1: Memulai Layanan Berbayar",
				TitleEN: "Chapter 1: Starting the Paid Service",
				ContentID: []string{
					"\"Ada tiga cara untuk bertahan hidup di dunia yang hancur. Sekarang, aku lupa beberapa di antaranya, tetapi satu hal pasti: kau yang membaca kata-kata ini akan selamat.\"",
					"Kereta bawah tanah jalur 3 berguncang pelan. Kim Dokja baru saja menyelesaikan bab terakhir dari novel web yang ia ikuti selama lebih dari sepuluh tahun.",
					"Tepat pukul 19:00, lampu gerbong padam. Makhluk aneh melayang muncul di udara: 'Layanan gratis telah berakhir.'",
				},
				ContentEN: []string{
					"\"There are three ways to survive in a ruined world. Now, I have forgotten a few, but one thing is certain: you who are reading this will survive.\"",
					"Subway Line 3 rattled softly as Kim Dokja finished reading the final chapter of the web novel he had followed for over ten years.",
					"At exactly 7:00 PM, the train lights flickered out. A floating creature with horns appeared in the darkness: 'The free service has now concluded.'",
				},
			},
		},
	},
	"10008": {
		Novel: domain.Novel{
			NovelID:           "10008",
			Title:             "The Beginning After The End",
			AlternativeTitles: []string{"TBATE"},
			Description:       "King Grey possessed unrivaled strength, wealth, and prestige, yet lived in solitary emptiness. Reborn into a new magical world as Arthur Leywin, he seeks to correct his past mistakes and protect those he loves.",
			CoverImage:        "https://images.unsplash.com/photo-1518709268805-4e9042af9f23?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1506703719100-a0f3a48c0f86?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "Adventure", "Fantasy", "Reincarnation"},
			Status:            "ONGOING",
			TotalChapters:     450,
			AverageScore:      90,
			Popularity:        175000,
			Year:              2017,
			Authors:           []string{"TurtleMe"},
			Format:            "WEB_NOVEL",
			Country:           "US",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"Past Life",
			"Awakening",
			"Mana Core",
		},
		KnownChapters: map[int]KnownChapter{
			1: {
				TitleID: "Bab 1: Kehidupan Masa Lalu",
				TitleEN: "Chapter 1: Past Life",
				ContentID: []string{
					"Di ranjang kematian yang mewah, Raja Grey menatap langit-langit kamarnya yang megah dengan perasaan hampa.",
					"Kekuatan dan takhta tidak memberinya kehangatan keluarga.",
					"Ketika kesadarannya kembali, dia mendapati dirinya sebagai bayi mungil yang digendong oleh seorang wanita berambut cokelat dengan senyum penuh kasih sayang.",
				},
				ContentEN: []string{
					"On a lavish deathbed, King Grey stared at the high vaulted ceiling with a deep sense of emptiness.",
					"Strength and authority had never granted him the warmth of a true family.",
					"When awareness returned, he found himself as a newborn infant cradled in the gentle arms of a brown-haired woman smiling down with boundless love.",
				},
			},
		},
	},
	"10009": {
		Novel: domain.Novel{
			NovelID:           "10009",
			Title:             "Shadow Slave",
			AlternativeTitles: []string{"Bayangan Budak"},
			Description:       "Growing up in poverty, Sunny was infected by the Nightmare Spell. Transported to a nightmare world of ancient gods and abominations, he awakens a rare Divine aspect with a strange flaw: he cannot lie.",
			CoverImage:        "https://images.unsplash.com/photo-1509198397868-475647b2a1e5?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1518709268805-4e9042af9f23?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "Adventure", "Dark Fantasy", "Supernatural"},
			Status:            "ONGOING",
			TotalChapters:     1800,
			AverageScore:      93,
			Popularity:        190000,
			Year:              2021,
			Authors:           []string{"Guiltythree"},
			Format:            "WEB_NOVEL",
			Country:           "RU",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"From the Shadows",
			"First Nightmare",
			"The Heroic Slaver",
		},
		KnownChapters: map[int]KnownChapter{
			1: {
				TitleID: "Bab 1: Dari Balik Bayangan",
				TitleEN: "Chapter 1: From the Shadows",
				ContentID: []string{
					"Kematian bukanlah akhir, melainkan awal dari mimpi buruk.",
					"Sunny duduk meringkuk di gang sempit pinggiran kota distrik kumuh NQSC, mendengarkan bisikan dingin di dalam kepalanya: 'Kau telah terpilih oleh Mantra Mimpi Buruk.'",
					"Dunia di sekelilingnya memudar menjadi kabut hitam tak berujung.",
				},
				ContentEN: []string{
					"Death was not the end, but merely the start of the nightmare.",
					"Sunny sat huddled in a narrow alley in the impoverished outskirts of NQSC, listening to the chilled whisper inside his mind: 'You have been chosen by the Nightmare Spell.'",
					"The world around him dissolved into an infinite black mist.",
				},
			},
		},
	},
	"10010": {
		Novel: domain.Novel{
			NovelID:           "10010",
			Title:             "Solo Leveling (Light Novel)",
			AlternativeTitles: []string{"나 혼자만 레벨업", "I Alone Level Up"},
			Description:       "Known as the Weakest Hunter of All Mankind, E-rank hunter Sung Jin-Woo is brutally slaughtered in a mysterious double dungeon. Instead of dying, he awakens with an interface that only he can see, granting him the unique ability to level up without limits.",
			CoverImage:        "https://images.unsplash.com/photo-1563089145-599997674d42?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1518709268805-4e9042af9f23?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "Fantasy", "System", "Monsters"},
			Status:            "FINISHED",
			TotalChapters:     270,
			AverageScore:      94,
			Popularity:        250000,
			Year:              2016,
			Authors:           []string{"Chugong", "추공"},
			Format:            "LIGHT_NOVEL",
			Country:           "KR",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"The E-Rank Hunter",
			"The Double Dungeon",
			"Statue of God",
		},
		KnownChapters: map[int]KnownChapter{
			1: {
				TitleID: "Bab 1: Hunter Peringkat-E",
				TitleEN: "Chapter 1: The E-Rank Hunter",
				ContentID: []string{
					"Ketika gerbang yang menghubungkan dunia manusia dengan dimensi monster pertama kali terbuka sepuluh tahun lalu, orang-orang tertentu terbangun dengan kekuatan gaib yang disebut 'Hunter'.",
					"Namun Sung Jin-Woo hanyalah seorang Hunter Peringkat-E, yang paling lemah di antara yang terlemah.",
					"Hari itu, di dalam dungeon ganda yang tersembunyi, patung-patung batu raksasa mulai menggerakkan mata mereka yang menyala merah.",
				},
				ContentEN: []string{
					"When the Gate connecting the human world to monster dimensions first opened ten years ago, certain individuals awakened with supernatural powers and were called 'Hunters'.",
					"Yet Sung Jin-Woo was merely an E-rank Hunter, widely dubbed the Weakest Hunter of All Mankind.",
					"That day, inside a hidden double dungeon, the colossal stone statues began moving their glowing crimson eyes.",
				},
			},
		},
	},
	"10017": {
		Novel: domain.Novel{
			NovelID:           "10017",
			Title:             "Renegade Immortal",
			AlternativeTitles: []string{"Xian Ni", "仙逆"},
			Description:       "Wang Lin is a very smart boy with loving parents. Although he and his parents are shunned by the rest of their relatives, his parents always held high hopes that he will one day become someone great. One day, Wang Lin suddenly gained the chance to walk the path of an immortal, but found that he only had mediocre talent. Watch Wang Lin as he breaks through his lack of talent and walks the path towards becoming a true immortal!",
			CoverImage:        "https://s4.anilist.co/file/anilistcdn/media/manga/cover/medium/55986-vkY74zhp8SQ2.jpg",
			Banner:            "https://images.unsplash.com/photo-1518709268805-4e9042af9f23?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "Adventure", "Fantasy", "Cultivation", "Xianxia"},
			Status:            "FINISHED",
			TotalChapters:     2088,
			AverageScore:      92,
			Popularity:        160000,
			Year:              2009,
			Authors:           []string{"Er Gen", "耳根"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
			Relations: []domain.MediaRelation{
				{Type: "ANIME", ID: 137653, Title: "Renegade Immortal", Role: "ADAPTATION"},
			},
		},
		ChapterTitles: []string{
			"Leaving the Village",
			"Heng Yue Sect",
			"The Mysterious Bead",
		},
	},
	"10018": {
		Novel: domain.Novel{
			NovelID:           "10018",
			Title:             "The Charismatic Charlie Wade",
			AlternativeTitles: []string{"The Amazing Son-in-Law", "Hero of Hearts", "上门龙婿", "Shang Men Long Xu", "Ye Chen"},
			Description:       "Charlie Wade was the live-in son-in-law that everyone despised, but his real identity as the heir of a prominent family remained a secret. He swore that one day, those who shunned him would kneel before him and beg for mercy! Follow Charlie Wade as he awakens the Apocalyptic Book and rises from a despised son-in-law to the Dragon of Aurous Hill.",
			CoverImage:        "https://images.unsplash.com/photo-1507679799987-c73779587ccf?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1486406146926-c627a92ad1ab?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Urban", "Action", "Drama", "Romance", "Billionaire"},
			Status:            "ONGOING",
			TotalChapters:     3750,
			AverageScore:      90,
			Popularity:        350000,
			Year:              2019,
			Authors:           []string{"Lord Leaf", "叶公子"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"The 70th Birthday Banquet",
			"Emgrand Group",
			"The Black Gold Card",
			"The Deal",
			"The True Dragon",
		},
		KnownChapters: map[int]KnownChapter{
			1: {
				TitleID: "Bab 1: Perjamuan Ulang Tahun ke-70",
				TitleEN: "Chapter 1: The 70th Birthday Banquet",
				ContentID: []string{
					"Lampu-lampu hias gemerlap menerangi kediaman keluarga Wilson yang megah.",
					"Malam ini adalah perjamuan ulang tahun ke-70 Nyonya Wilson, kepala keluarga Wilson. Cucu-cucu beserta pasangan mereka berkumpul mengelilinginya untuk menyerahkan hadiah-hadiah mewah mereka.",
					"\"Nenek, kudengar Nenek menyukai teh Tiongkok. Aku mencari ke mana-mana demi mendapatkan teh Pu'er berusia seabad senilai setengah juta dolar ini untuk kupersembahkan kepada Nenek.\"",
					"\"Nenek, Nenek adalah penganut Buddha yang taat. Patung Buddha ini diukir dari batu giok Hetian asli, dan nilainya mencapai tujuh ratus ribu dolar...\"",
					"Melihat hadiah-hadiah yang dibungkus rapi di hadapannya, Nyonya Wilson tertawa terbahak-bahak. Suasana begitu hangat dan membahagiakan.",
					"Tiba-tiba, Charlie Wade, cucu menantu tertua Nyonya Wilson, berbicara:",
					"\"Nenek, bisakah Nenek meminjamkan aku satu juta dolar? Bibi Lewis dari panti asuhan didiagnosis menderita uremia, dan aku membutuhkan uang itu untuk perawatannya...\"",
					"Seluruh keluarga Wilson terperangah kaget. Semua orang menatap Charlie dengan kebingungan dan rasa tidak percaya.",
					"Cucu menantu yang menumpang hidup ini benar-benar keterlaluan dan tidak tahu malu! Bukan saja dia tidak menyiapkan hadiah untuk ulang tahun Nyonya Wilson, tapi dia malah berani meminta uang satu juta dolar!",
					"Tiga tahun lalu, Tuan Wilson tua yang saat itu masih hidup dan sehat, suatu hari membawa pulang Charlie dan bersikeras menikahkannya dengan cucu tertuanya, Claire Wilson. Saat itu, Charlie miskin dan sengsara seperti pengemis.",
					"Tuan Wilson meninggal tak lama setelah mereka menikah. Sejak saat itu, semua orang di keluarga Wilson sengaja berusaha mengusirnya. Namun Charlie tetap acuh tak acuh terhadap ejekan itu, hidup tenang sebagai menantu yang menumpang di keluarga Wilson demi janji pada kakek Claire.",
				},
				ContentEN: []string{
					"Decorative lights and illuminants lit up the extravagant Wilson family mansion.",
					"Tonight was the 70th birthday banquet of Lady Wilson, the head of the Wilson family. Her grandchildren and their spouses gathered around her to hand her their luxurious gifts.",
					"\"Grandma, I heard that you love Chinese tea. I looked high and low for this century-old Pu'er tea worth half a million dollars to present it to you.\"",
					"\"Grandma, you are a devoted Buddhist. This Buddha statue is carved from authentic Hetian jade, and it is worth seven hundred thousand dollars...\"",
					"Looking at the nicely wrapped gifts in front of her, Lady Wilson laughed heartily. The entire ambiance was harmonious and happy.",
					"Suddenly, Charlie Wade, Lady Wilson's eldest grandson-in-law, spoke:",
					"\"Grandma, could you lend me a million dollars, please? Mrs. Lewis from the welfare home is diagnosed with uremia, and I need the money for her treatment...\"",
					"The entire Wilson family gaped in extreme shock. Everyone stared at Charlie with bewilderment and disbelief.",
					"This live-in grandson-in-law was overly atrocious and bold! Not only did he not prepare a gift for Lady Wilson on her birthday, but he actually had the audacity to ask her for one million dollars!",
					"Three years ago, Old Lord Wilson, who was still alive and well back then, had come home with Charlie one day and insisted on marrying him to his eldest granddaughter, Claire Wilson. Back then, Charlie was as poor and miserable as a beggar.",
					"Lord Wilson passed away shortly after they got married. Ever since, everyone in the Wilson family had been deliberately trying to drive him away. Charlie, however, remained indifferent and unaffected by the ridicule, living quietly in the Wilson household as a live-in son-in-law.",
				},
			},
		},
	},
	"10019": {
		Novel: domain.Novel{
			NovelID:           "10019",
			Title:             "The Legendary Mechanic",
			AlternativeTitles: []string{"超神机械师", "Chao Shen Ji Xie Shi"},
			Description:       "Han Xiao, a veteran pro-gamer of the hit VR MMORPG Galaxy, wakes up inside the game world as an NPC before the beta launch. Armed with his future knowledge and a player-style interface, he climbs from an ordinary mechanic to a galactic legend.",
			CoverImage:        "https://images.unsplash.com/photo-1518770660439-4636190af475?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1451187580459-43490279c0fa?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "Sci-Fi", "Adventure", "Comedy", "Game"},
			Status:            "FINISHED",
			TotalChapters:     1463,
			AverageScore:      93,
			Popularity:        290000,
			Year:              2017,
			Authors:           []string{"Chocolion", "齐佩甲"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"Awakening in the Lab",
			"The Mechanic Class",
			"Escape Plan",
		},
	},
	"10020": {
		Novel: domain.Novel{
			NovelID:           "10020",
			Title:             "Martial Peak",
			AlternativeTitles: []string{"武炼巅峰", "Wu Lian Dian Feng"},
			Description:       "The journey to the martial peak is a lonely, solitary, and long one. In the face of adversity, you must survive and remain unyielding. Yang Kai, a humble trial disciple of High Heaven Pavilion, discovers a mysterious Black Book that sets him on the path to the pinnacle of martial arts.",
			CoverImage:        "https://images.unsplash.com/photo-1519681393784-d120267933ba?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1464822759023-fed622ff2c3b?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "Adventure", "Fantasy", "Martial Arts", "Cultivation"},
			Status:            "FINISHED",
			TotalChapters:     6009,
			AverageScore:      89,
			Popularity:        310000,
			Year:              2013,
			Authors:           []string{"Momo", "莫默"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"Trial Disciple",
			"The Stone Pillow",
			"Body Tempering",
		},
	},
	"10021": {
		Novel: domain.Novel{
			NovelID:           "10021",
			Title:             "Super Gene",
			AlternativeTitles: []string{"超级神基因", "Super God Gene"},
			Description:       "In the magnificent interstellar era, mankind unlocked teleportation into God's Sanctuary—a realm filled with mutated creatures whose flesh grants evolutionary gene points. Han Sen begins at the bottom and strives to evolve to the apex of all beings.",
			CoverImage:        "https://images.unsplash.com/photo-1534447677768-be436bb09401?w=600&auto=format&fit=crop&q=80",
			Banner:            "https://images.unsplash.com/photo-1462331940025-496dfbfc7564?w=1200&auto=format&fit=crop&q=80",
			Genres:            []string{"Action", "Adventure", "Sci-Fi", "Fantasy", "Martial Arts"},
			Status:            "FINISHED",
			TotalChapters:     3462,
			AverageScore:      90,
			Popularity:        275000,
			Year:              2014,
			Authors:           []string{"Twelve Winged Dark Seraphim", "十二翼黑暗炽天使"},
			Format:            "WEB_NOVEL",
			Country:           "CN",
			IsAdult:           false,
		},
		ChapterTitles: []string{
			"God's Sanctuary",
			"The Black Beetle",
			"Sacred-Blood Creature",
		},
	},
}

func searchCatalog(q domain.NovelQuery) []domain.Novel {
	kw := strings.ToLower(strings.TrimSpace(q.Keyword))
	var matches []domain.Novel
	for _, entry := range webNovelsCatalog {
		n := entry.Novel
		if q.Country != "" && !strings.EqualFold(n.Country, q.Country) {
			continue
		}
		if q.Status != "" && !strings.EqualFold(n.Status, q.Status) {
			continue
		}
		if q.Format != "" && !strings.EqualFold(n.Format, q.Format) {
			continue
		}
		if len(q.Formats) > 0 {
			formatMatched := false
			for _, reqF := range q.Formats {
				if strings.EqualFold(n.Format, reqF) {
					formatMatched = true
					break
				}
			}
			if !formatMatched {
				continue
			}
		}
		if len(q.Genres) > 0 {
			genreMatched := false
			for _, reqG := range q.Genres {
				for _, g := range n.Genres {
					if strings.EqualFold(g, reqG) {
						genreMatched = true
						break
					}
				}
				if genreMatched {
					break
				}
			}
			if !genreMatched {
				continue
			}
		}
		if len(q.Authors) > 0 {
			authMatched := false
			for _, reqA := range q.Authors {
				reqALower := strings.ToLower(reqA)
				for _, a := range n.Authors {
					if strings.Contains(strings.ToLower(a), reqALower) {
						authMatched = true
						break
					}
				}
				if authMatched {
					break
				}
			}
			if !authMatched {
				continue
			}
		}
		if kw != "" {
			if strings.Contains(strings.ToLower(n.Title), kw) {
				matches = append(matches, n)
				continue
			}
			matched := false
			for _, alt := range n.AlternativeTitles {
				if strings.Contains(strings.ToLower(alt), kw) {
					matches = append(matches, n)
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			for _, auth := range n.Authors {
				if strings.Contains(strings.ToLower(auth), kw) {
					matches = append(matches, n)
					break
				}
			}
			continue
		}
		matches = append(matches, n)
	}
	return matches
}

func findInCatalog(id string) *CatalogNovel {
	if entry, ok := webNovelsCatalog[id]; ok {
		return &entry
	}
	return nil
}
