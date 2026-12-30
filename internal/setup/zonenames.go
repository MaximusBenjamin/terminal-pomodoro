// Code made from the tz database (Go's zoneinfo.zip, zone.tab and
// iso3166.tab). The cities under severalZones are picked by hand.

package setup

// cityZones are the zones of zone.tab: a city is the last part of one.
const cityZones = `Africa/Abidjan Africa/Accra Africa/Addis_Ababa Africa/Algiers Africa/Asmara Africa/Bamako
Africa/Bangui Africa/Banjul Africa/Bissau Africa/Blantyre Africa/Brazzaville Africa/Bujumbura
Africa/Cairo Africa/Casablanca Africa/Ceuta Africa/Conakry Africa/Dakar Africa/Dar_es_Salaam
Africa/Djibouti Africa/Douala Africa/El_Aaiun Africa/Freetown Africa/Gaborone Africa/Harare
Africa/Johannesburg Africa/Juba Africa/Kampala Africa/Khartoum Africa/Kigali Africa/Kinshasa
Africa/Lagos Africa/Libreville Africa/Lome Africa/Luanda Africa/Lubumbashi Africa/Lusaka
Africa/Malabo Africa/Maputo Africa/Maseru Africa/Mbabane Africa/Mogadishu Africa/Monrovia
Africa/Nairobi Africa/Ndjamena Africa/Niamey Africa/Nouakchott Africa/Ouagadougou Africa/Porto-Novo
Africa/Sao_Tome Africa/Tripoli Africa/Tunis Africa/Windhoek America/Adak America/Anchorage
America/Anguilla America/Antigua America/Araguaina America/Argentina/Buenos_Aires
America/Argentina/Catamarca America/Argentina/Cordoba America/Argentina/Jujuy
America/Argentina/La_Rioja America/Argentina/Mendoza America/Argentina/Rio_Gallegos
America/Argentina/Salta America/Argentina/San_Juan America/Argentina/San_Luis
America/Argentina/Tucuman America/Argentina/Ushuaia America/Aruba America/Asuncion America/Atikokan
America/Bahia America/Bahia_Banderas America/Barbados America/Belem America/Belize
America/Blanc-Sablon America/Boa_Vista America/Bogota America/Boise America/Cambridge_Bay
America/Campo_Grande America/Cancun America/Caracas America/Cayenne America/Cayman America/Chicago
America/Chihuahua America/Ciudad_Juarez America/Costa_Rica America/Coyhaique America/Creston
America/Cuiaba America/Curacao America/Danmarkshavn America/Dawson America/Dawson_Creek
America/Denver America/Detroit America/Dominica America/Edmonton America/Eirunepe
America/El_Salvador America/Fort_Nelson America/Fortaleza America/Glace_Bay America/Goose_Bay
America/Grand_Turk America/Grenada America/Guadeloupe America/Guatemala America/Guayaquil
America/Guyana America/Halifax America/Havana America/Hermosillo America/Indiana/Indianapolis
America/Indiana/Knox America/Indiana/Marengo America/Indiana/Petersburg America/Indiana/Tell_City
America/Indiana/Vevay America/Indiana/Vincennes America/Indiana/Winamac America/Inuvik
America/Iqaluit America/Jamaica America/Juneau America/Kentucky/Louisville
America/Kentucky/Monticello America/Kralendijk America/La_Paz America/Lima America/Los_Angeles
America/Lower_Princes America/Maceio America/Managua America/Manaus America/Marigot
America/Martinique America/Matamoros America/Mazatlan America/Menominee America/Merida
America/Metlakatla America/Mexico_City America/Miquelon America/Moncton America/Monterrey
America/Montevideo America/Montserrat America/Nassau America/New_York America/Nome America/Noronha
America/North_Dakota/Beulah America/North_Dakota/Center America/North_Dakota/New_Salem America/Nuuk
America/Ojinaga America/Panama America/Paramaribo America/Phoenix America/Port-au-Prince
America/Port_of_Spain America/Porto_Velho America/Puerto_Rico America/Punta_Arenas
America/Rankin_Inlet America/Recife America/Regina America/Resolute America/Rio_Branco
America/Santarem America/Santiago America/Santo_Domingo America/Sao_Paulo America/Scoresbysund
America/Sitka America/St_Barthelemy America/St_Johns America/St_Kitts America/St_Lucia
America/St_Thomas America/St_Vincent America/Swift_Current America/Tegucigalpa America/Thule
America/Tijuana America/Toronto America/Tortola America/Vancouver America/Whitehorse
America/Winnipeg America/Yakutat Antarctica/Casey Antarctica/Davis Antarctica/DumontDUrville
Antarctica/Macquarie Antarctica/Mawson Antarctica/McMurdo Antarctica/Palmer Antarctica/Rothera
Antarctica/Syowa Antarctica/Troll Antarctica/Vostok Arctic/Longyearbyen Asia/Aden Asia/Almaty
Asia/Amman Asia/Anadyr Asia/Aqtau Asia/Aqtobe Asia/Ashgabat Asia/Atyrau Asia/Baghdad Asia/Bahrain
Asia/Baku Asia/Bangkok Asia/Barnaul Asia/Beirut Asia/Bishkek Asia/Brunei Asia/Chita Asia/Colombo
Asia/Damascus Asia/Dhaka Asia/Dili Asia/Dubai Asia/Dushanbe Asia/Famagusta Asia/Gaza Asia/Hebron
Asia/Ho_Chi_Minh Asia/Hong_Kong Asia/Hovd Asia/Irkutsk Asia/Jakarta Asia/Jayapura Asia/Jerusalem
Asia/Kabul Asia/Kamchatka Asia/Karachi Asia/Kathmandu Asia/Khandyga Asia/Kolkata Asia/Krasnoyarsk
Asia/Kuala_Lumpur Asia/Kuching Asia/Kuwait Asia/Macau Asia/Magadan Asia/Makassar Asia/Manila
Asia/Muscat Asia/Nicosia Asia/Novokuznetsk Asia/Novosibirsk Asia/Omsk Asia/Oral Asia/Phnom_Penh
Asia/Pontianak Asia/Pyongyang Asia/Qatar Asia/Qostanay Asia/Qyzylorda Asia/Riyadh Asia/Sakhalin
Asia/Samarkand Asia/Seoul Asia/Shanghai Asia/Singapore Asia/Srednekolymsk Asia/Taipei Asia/Tashkent
Asia/Tbilisi Asia/Tehran Asia/Thimphu Asia/Tokyo Asia/Tomsk Asia/Ulaanbaatar Asia/Urumqi
Asia/Ust-Nera Asia/Vientiane Asia/Vladivostok Asia/Yakutsk Asia/Yangon Asia/Yekaterinburg
Asia/Yerevan Atlantic/Azores Atlantic/Bermuda Atlantic/Canary Atlantic/Cape_Verde Atlantic/Faroe
Atlantic/Madeira Atlantic/Reykjavik Atlantic/South_Georgia Atlantic/St_Helena Atlantic/Stanley
Australia/Adelaide Australia/Brisbane Australia/Broken_Hill Australia/Darwin Australia/Eucla
Australia/Hobart Australia/Lindeman Australia/Lord_Howe Australia/Melbourne Australia/Perth
Australia/Sydney Europe/Amsterdam Europe/Andorra Europe/Astrakhan Europe/Athens Europe/Belgrade
Europe/Berlin Europe/Bratislava Europe/Brussels Europe/Bucharest Europe/Budapest Europe/Busingen
Europe/Chisinau Europe/Copenhagen Europe/Dublin Europe/Gibraltar Europe/Guernsey Europe/Helsinki
Europe/Isle_of_Man Europe/Istanbul Europe/Jersey Europe/Kaliningrad Europe/Kirov Europe/Kyiv
Europe/Lisbon Europe/Ljubljana Europe/London Europe/Luxembourg Europe/Madrid Europe/Malta
Europe/Mariehamn Europe/Minsk Europe/Monaco Europe/Moscow Europe/Oslo Europe/Paris Europe/Podgorica
Europe/Prague Europe/Riga Europe/Rome Europe/Samara Europe/San_Marino Europe/Sarajevo Europe/Saratov
Europe/Simferopol Europe/Skopje Europe/Sofia Europe/Stockholm Europe/Tallinn Europe/Tirane
Europe/Ulyanovsk Europe/Vaduz Europe/Vatican Europe/Vienna Europe/Vilnius Europe/Volgograd
Europe/Warsaw Europe/Zagreb Europe/Zurich Indian/Antananarivo Indian/Chagos Indian/Christmas
Indian/Cocos Indian/Comoro Indian/Kerguelen Indian/Mahe Indian/Maldives Indian/Mauritius
Indian/Mayotte Indian/Reunion Pacific/Apia Pacific/Auckland Pacific/Bougainville Pacific/Chatham
Pacific/Chuuk Pacific/Easter Pacific/Efate Pacific/Fakaofo Pacific/Fiji Pacific/Funafuti
Pacific/Galapagos Pacific/Gambier Pacific/Guadalcanal Pacific/Guam Pacific/Honolulu Pacific/Kanton
Pacific/Kiritimati Pacific/Kosrae Pacific/Kwajalein Pacific/Majuro Pacific/Marquesas Pacific/Midway
Pacific/Nauru Pacific/Niue Pacific/Norfolk Pacific/Noumea Pacific/Pago_Pago Pacific/Palau
Pacific/Pitcairn Pacific/Pohnpei Pacific/Port_Moresby Pacific/Rarotonga Pacific/Saipan
Pacific/Tahiti Pacific/Tarawa Pacific/Tongatapu Pacific/Wake Pacific/Wallis`

// otherZones are the older and the short names.
const otherZones = `Africa/Asmera Africa/Timbuktu America/Argentina/ComodRivadavia America/Atka America/Buenos_Aires
America/Catamarca America/Coral_Harbour America/Cordoba America/Ensenada America/Fort_Wayne
America/Godthab America/Indianapolis America/Jujuy America/Knox_IN America/Louisville
America/Mendoza America/Montreal America/Nipigon America/Pangnirtung America/Porto_Acre
America/Rainy_River America/Rosario America/Santa_Isabel America/Shiprock America/Thunder_Bay
America/Virgin America/Yellowknife Antarctica/South_Pole Asia/Ashkhabad Asia/Calcutta
Asia/Choibalsan Asia/Chongqing Asia/Chungking Asia/Dacca Asia/Harbin Asia/Istanbul Asia/Kashgar
Asia/Katmandu Asia/Macao Asia/Rangoon Asia/Saigon Asia/Tel_Aviv Asia/Thimbu Asia/Ujung_Pandang
Asia/Ulan_Bator Atlantic/Faeroe Atlantic/Jan_Mayen Australia/ACT Australia/Canberra Australia/Currie
Australia/LHI Australia/NSW Australia/North Australia/Queensland Australia/South Australia/Tasmania
Australia/Victoria Australia/West Australia/Yancowinna Brazil/Acre Brazil/DeNoronha Brazil/East
Brazil/West CET CST6CDT Canada/Atlantic Canada/Central Canada/Eastern Canada/Mountain
Canada/Newfoundland Canada/Pacific Canada/Saskatchewan Canada/Yukon Chile/Continental
Chile/EasterIsland Cuba EET EST EST5EDT Egypt Eire Etc/GMT Etc/GMT0 Etc/Greenwich Etc/UCT Etc/UTC
Etc/Universal Etc/Zulu Europe/Belfast Europe/Kiev Europe/Nicosia Europe/Tiraspol Europe/Uzhgorod
Europe/Zaporozhye GB GB-Eire GMT GMT+0 GMT-0 GMT0 Greenwich HST Hongkong Iceland Iran Israel Jamaica
Japan Kwajalein Libya MET MST MST7MDT Mexico/BajaNorte Mexico/BajaSur Mexico/General NZ NZ-CHAT
Navajo PRC PST8PDT Pacific/Enderbury Pacific/Johnston Pacific/Ponape Pacific/Samoa Pacific/Truk
Pacific/Yap Poland Portugal ROC ROK Singapore Turkey UCT US/Alaska US/Aleutian US/Arizona US/Central
US/East-Indiana US/Eastern US/Hawaii US/Indiana-Starke US/Michigan US/Mountain US/Pacific US/Samoa
UTC Universal W-SU WET Zulu`

// countryZones are the countries that have one clock.
var countryZones = map[string]string{
	"Afghanistan":                    "Asia/Kabul",
	"Albania":                        "Europe/Tirane",
	"Algeria":                        "Africa/Algiers",
	"American Samoa":                 "Pacific/Pago_Pago",
	"Andorra":                        "Europe/Andorra",
	"Angola":                         "Africa/Luanda",
	"Anguilla":                       "America/Anguilla",
	"Antigua & Barbuda":              "America/Antigua",
	"Argentina":                      "America/Argentina/Buenos_Aires",
	"Armenia":                        "Asia/Yerevan",
	"Aruba":                          "America/Aruba",
	"Austria":                        "Europe/Vienna",
	"Azerbaijan":                     "Asia/Baku",
	"Bahamas":                        "America/Nassau",
	"Bahrain":                        "Asia/Bahrain",
	"Bangladesh":                     "Asia/Dhaka",
	"Barbados":                       "America/Barbados",
	"Belarus":                        "Europe/Minsk",
	"Belgium":                        "Europe/Brussels",
	"Belize":                         "America/Belize",
	"Benin":                          "Africa/Porto-Novo",
	"Bermuda":                        "Atlantic/Bermuda",
	"Bhutan":                         "Asia/Thimphu",
	"Bolivia":                        "America/La_Paz",
	"Bosnia & Herzegovina":           "Europe/Sarajevo",
	"Botswana":                       "Africa/Gaborone",
	"British Indian Ocean Territory": "Indian/Chagos",
	"British Virgin Islands":         "America/Tortola",
	"Brunei":                         "Asia/Brunei",
	"Bulgaria":                       "Europe/Sofia",
	"Burkina Faso":                   "Africa/Ouagadougou",
	"Burundi":                        "Africa/Bujumbura",
	"Cambodia":                       "Asia/Phnom_Penh",
	"Cameroon":                       "Africa/Douala",
	"Cape Verde":                     "Atlantic/Cape_Verde",
	"Caribbean NL":                   "America/Kralendijk",
	"Cayman Islands":                 "America/Cayman",
	"Central African Rep.":           "Africa/Bangui",
	"Chad":                           "Africa/Ndjamena",
	"Christmas Island":               "Indian/Christmas",
	"Cocos Islands":                  "Indian/Cocos",
	"Colombia":                       "America/Bogota",
	"Comoros":                        "Indian/Comoro",
	"Congo":                          "Africa/Brazzaville",
	"Cook Islands":                   "Pacific/Rarotonga",
	"Costa Rica":                     "America/Costa_Rica",
	"Croatia":                        "Europe/Zagreb",
	"Cuba":                           "America/Havana",
	"Curaçao":                        "America/Curacao",
	"Cyprus":                         "Asia/Nicosia",
	"Czech Republic":                 "Europe/Prague",
	"Côte d’Ivoire":                  "Africa/Abidjan",
	"Denmark":                        "Europe/Copenhagen",
	"Djibouti":                       "Africa/Djibouti",
	"Dominica":                       "America/Dominica",
	"Dominican Republic":             "America/Santo_Domingo",
	"East Timor":                     "Asia/Dili",
	"Egypt":                          "Africa/Cairo",
	"El Salvador":                    "America/El_Salvador",
	"Equatorial Guinea":              "Africa/Malabo",
	"Eritrea":                        "Africa/Asmara",
	"Estonia":                        "Europe/Tallinn",
	"Eswatini":                       "Africa/Mbabane",
	"Ethiopia":                       "Africa/Addis_Ababa",
	"Falkland Islands":               "Atlantic/Stanley",
	"Faroe Islands":                  "Atlantic/Faroe",
	"Fiji":                           "Pacific/Fiji",
	"Finland":                        "Europe/Helsinki",
	"France":                         "Europe/Paris",
	"French Guiana":                  "America/Cayenne",
	"French S. Terr.":                "Indian/Kerguelen",
	"Gabon":                          "Africa/Libreville",
	"Gambia":                         "Africa/Banjul",
	"Georgia":                        "Asia/Tbilisi",
	"Germany":                        "Europe/Berlin",
	"Ghana":                          "Africa/Accra",
	"Gibraltar":                      "Europe/Gibraltar",
	"Greece":                         "Europe/Athens",
	"Grenada":                        "America/Grenada",
	"Guadeloupe":                     "America/Guadeloupe",
	"Guam":                           "Pacific/Guam",
	"Guatemala":                      "America/Guatemala",
	"Guernsey":                       "Europe/Guernsey",
	"Guinea":                         "Africa/Conakry",
	"Guinea-Bissau":                  "Africa/Bissau",
	"Guyana":                         "America/Guyana",
	"Haiti":                          "America/Port-au-Prince",
	"Honduras":                       "America/Tegucigalpa",
	"Hong Kong":                      "Asia/Hong_Kong",
	"Hungary":                        "Europe/Budapest",
	"Iceland":                        "Atlantic/Reykjavik",
	"India":                          "Asia/Kolkata",
	"Iran":                           "Asia/Tehran",
	"Iraq":                           "Asia/Baghdad",
	"Ireland":                        "Europe/Dublin",
	"Isle of Man":                    "Europe/Isle_of_Man",
	"Israel":                         "Asia/Jerusalem",
	"Italy":                          "Europe/Rome",
	"Jamaica":                        "America/Jamaica",
	"Japan":                          "Asia/Tokyo",
	"Jersey":                         "Europe/Jersey",
	"Jordan":                         "Asia/Amman",
	"Kazakhstan":                     "Asia/Almaty",
	"Kenya":                          "Africa/Nairobi",
	"Kuwait":                         "Asia/Kuwait",
	"Kyrgyzstan":                     "Asia/Bishkek",
	"Laos":                           "Asia/Vientiane",
	"Latvia":                         "Europe/Riga",
	"Lebanon":                        "Asia/Beirut",
	"Lesotho":                        "Africa/Maseru",
	"Liberia":                        "Africa/Monrovia",
	"Libya":                          "Africa/Tripoli",
	"Liechtenstein":                  "Europe/Vaduz",
	"Lithuania":                      "Europe/Vilnius",
	"Luxembourg":                     "Europe/Luxembourg",
	"Macau":                          "Asia/Macau",
	"Madagascar":                     "Indian/Antananarivo",
	"Malawi":                         "Africa/Blantyre",
	"Malaysia":                       "Asia/Kuala_Lumpur",
	"Maldives":                       "Indian/Maldives",
	"Mali":                           "Africa/Bamako",
	"Malta":                          "Europe/Malta",
	"Marshall Islands":               "Pacific/Majuro",
	"Martinique":                     "America/Martinique",
	"Mauritania":                     "Africa/Nouakchott",
	"Mauritius":                      "Indian/Mauritius",
	"Mayotte":                        "Indian/Mayotte",
	"Moldova":                        "Europe/Chisinau",
	"Monaco":                         "Europe/Monaco",
	"Montenegro":                     "Europe/Podgorica",
	"Montserrat":                     "America/Montserrat",
	"Morocco":                        "Africa/Casablanca",
	"Mozambique":                     "Africa/Maputo",
	"Myanmar":                        "Asia/Yangon",
	"Namibia":                        "Africa/Windhoek",
	"Nauru":                          "Pacific/Nauru",
	"Nepal":                          "Asia/Kathmandu",
	"Netherlands":                    "Europe/Amsterdam",
	"New Caledonia":                  "Pacific/Noumea",
	"Nicaragua":                      "America/Managua",
	"Niger":                          "Africa/Niamey",
	"Nigeria":                        "Africa/Lagos",
	"Niue":                           "Pacific/Niue",
	"Norfolk Island":                 "Pacific/Norfolk",
	"North Korea":                    "Asia/Pyongyang",
	"North Macedonia":                "Europe/Skopje",
	"Northern Mariana Islands":       "Pacific/Saipan",
	"Norway":                         "Europe/Oslo",
	"Oman":                           "Asia/Muscat",
	"Pakistan":                       "Asia/Karachi",
	"Palau":                          "Pacific/Palau",
	"Palestine":                      "Asia/Gaza",
	"Panama":                         "America/Panama",
	"Paraguay":                       "America/Asuncion",
	"Peru":                           "America/Lima",
	"Philippines":                    "Asia/Manila",
	"Pitcairn":                       "Pacific/Pitcairn",
	"Poland":                         "Europe/Warsaw",
	"Puerto Rico":                    "America/Puerto_Rico",
	"Qatar":                          "Asia/Qatar",
	"Romania":                        "Europe/Bucharest",
	"Rwanda":                         "Africa/Kigali",
	"Réunion":                        "Indian/Reunion",
	"Samoa":                          "Pacific/Apia",
	"San Marino":                     "Europe/San_Marino",
	"Sao Tome & Principe":            "Africa/Sao_Tome",
	"Saudi Arabia":                   "Asia/Riyadh",
	"Senegal":                        "Africa/Dakar",
	"Serbia":                         "Europe/Belgrade",
	"Seychelles":                     "Indian/Mahe",
	"Sierra Leone":                   "Africa/Freetown",
	"Singapore":                      "Asia/Singapore",
	"Slovakia":                       "Europe/Bratislava",
	"Slovenia":                       "Europe/Ljubljana",
	"Solomon Islands":                "Pacific/Guadalcanal",
	"Somalia":                        "Africa/Mogadishu",
	"South Africa":                   "Africa/Johannesburg",
	"South Georgia & the South Sandwich Islands": "Atlantic/South_Georgia",
	"South Korea":          "Asia/Seoul",
	"South Sudan":          "Africa/Juba",
	"Sri Lanka":            "Asia/Colombo",
	"St Barthelemy":        "America/St_Barthelemy",
	"St Helena":            "Atlantic/St_Helena",
	"St Kitts & Nevis":     "America/St_Kitts",
	"St Lucia":             "America/St_Lucia",
	"St Maarten":           "America/Lower_Princes",
	"St Martin":            "America/Marigot",
	"St Pierre & Miquelon": "America/Miquelon",
	"St Vincent":           "America/St_Vincent",
	"Sudan":                "Africa/Khartoum",
	"Suriname":             "America/Paramaribo",
	"Svalbard & Jan Mayen": "Arctic/Longyearbyen",
	"Sweden":               "Europe/Stockholm",
	"Switzerland":          "Europe/Zurich",
	"Syria":                "Asia/Damascus",
	"Taiwan":               "Asia/Taipei",
	"Tajikistan":           "Asia/Dushanbe",
	"Tanzania":             "Africa/Dar_es_Salaam",
	"Thailand":             "Asia/Bangkok",
	"Togo":                 "Africa/Lome",
	"Tokelau":              "Pacific/Fakaofo",
	"Tonga":                "Pacific/Tongatapu",
	"Trinidad & Tobago":    "America/Port_of_Spain",
	"Tunisia":              "Africa/Tunis",
	"Turkey":               "Europe/Istanbul",
	"Turkmenistan":         "Asia/Ashgabat",
	"Turks & Caicos Is":    "America/Grand_Turk",
	"Tuvalu":               "Pacific/Funafuti",
	"US Virgin Islands":    "America/St_Thomas",
	"Uganda":               "Africa/Kampala",
	"United Arab Emirates": "Asia/Dubai",
	"United Kingdom":       "Europe/London",
	"Uruguay":              "America/Montevideo",
	"Uzbekistan":           "Asia/Samarkand",
	"Vanuatu":              "Pacific/Efate",
	"Vatican City":         "Europe/Vatican",
	"Venezuela":            "America/Caracas",
	"Vietnam":              "Asia/Ho_Chi_Minh",
	"Wallis & Futuna":      "Pacific/Wallis",
	"Western Sahara":       "Africa/El_Aaiun",
	"Yemen":                "Asia/Aden",
	"Zambia":               "Africa/Lusaka",
	"Zimbabwe":             "Africa/Harare",
	"Åland Islands":        "Europe/Mariehamn",
}

// severalZones are the countries with more, and cities to type instead.
var severalZones = map[string]string{
	"Australia":        "sydney, brisbane, adelaide or perth",
	"Brazil":           "sao paulo, manaus or rio branco",
	"Canada":           "halifax, toronto, winnipeg, edmonton or vancouver",
	"Chile":            "santiago or punta arenas",
	"China":            "beijing or urumqi",
	"DR Congo":         "kinshasa or lubumbashi",
	"Ecuador":          "guayaquil or galapagos",
	"French Polynesia": "tahiti or marquesas",
	"Greenland":        "nuuk or thule",
	"Indonesia":        "jakarta, makassar or jayapura",
	"Kiribati":         "tarawa or kiritimati",
	"Mexico":           "mexico city, cancun, chihuahua or tijuana",
	"Micronesia":       "chuuk or pohnpei",
	"Mongolia":         "ulaanbaatar or hovd",
	"New Zealand":      "auckland or chatham",
	"Papua New Guinea": "port moresby or bougainville",
	"Portugal":         "lisbon or azores",
	"Russia":           "moscow, yekaterinburg, novosibirsk or vladivostok",
	"Spain":            "madrid or canary",
	"Ukraine":          "kyiv or simferopol",
	"United States":    "new york, chicago, denver or los angeles",
}
