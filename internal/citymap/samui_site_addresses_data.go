package citymap

// Immutable, individually screened public-place observations from Overture
// Places 2026-12-16.0. Reproduce the selection as described in
// doc/samui-site-addresses.md. The entries are not physical-building addresses.
var samuiSiteAddresses = map[string]samuiSiteAddress{
	"samui-osm-way-1553637453": {
		way: "way/1553637453", version: 1, geometry: "b994451dfd6e790cd9325963749ac34c216b52962078b0a2059a3da4a1014ade",
		footprintName: "Stay Inn", anchorID: "", anchorVersion: 0, anchorName: "",
		place: "Stay Inn", address: "328/19 Moo 3 Chonvitee", gers: "410a4315-0366-4400-bfc7-e63dad84657c",
		match: "same_name_inside",
	},
	"samui-osm-way-524990165": {
		way: "way/524990165", version: 1, geometry: "54e2368f72048cfaa765da620f9a141a8865c7f4ed6bff23e9d437a53c924b4a",
		footprintName: "O2K Fitness", anchorID: "", anchorVersion: 0, anchorName: "",
		place: "O2K Fitness", address: "8/1 ม.6 ต.แม่น้ำ อ.เกาะสมุย จ.สุราษฎร์ธานี", gers: "d4f70f25-f8cf-4583-8082-c36d6f307670",
		match: "same_name_inside",
	},
	"samui-osm-way-1583105804": {
		way: "way/1583105804", version: 1, geometry: "1038558c636df34a3ecb645179ebf4da4068811d8076026918608d1f321d6529",
		footprintName: "เชลล์", anchorID: "", anchorVersion: 0, anchorName: "",
		place: "Shell", address: "20/4 M.1", gers: "775f4b28-a33c-4855-afad-7617b721f16b",
		match: "same_name_inside",
	},
	"samui-osm-way-169779885": {
		way: "way/169779885", version: 2, geometry: "a94b113625c813e76ce6b19175585ce298e5439e2af15ede8bd5349bea489b1c",
		footprintName: "", anchorID: "node/5919647885", anchorVersion: 2, anchorName: "Villa Kalyana",
		place: "Villa Kalyana", address: "113, Laem Sor Beach, 1 Santi Sook 1 Rd", gers: "968f7c1a-7566-4e1d-b076-ce08f1c612b3",
		match: "osm_poi_same_name_near",
	},
	"samui-osm-way-528664033": {
		way: "way/528664033", version: 1, geometry: "b60c774a21130e29e0fcfa8fb513f71043f64c2155fe1751096c5fadb12fde87",
		footprintName: "", anchorID: "node/2638520837", anchorVersion: 5, anchorName: "Tops Daily",
		place: "Tops Daily", address: "เลขที่ 51/5 หมู่ที่ 2 ตำบลมะเร็ต อำเภอเกาะสมุย สุราษฎร์ธานี 84310", gers: "b745aeba-a4b2-40df-9998-038a1b9b85cb",
		match: "osm_poi_same_name_inside",
	},
	"samui-osm-way-544324396": {
		way: "way/544324396", version: 4, geometry: "2cebf493ceb12c5aa332a26110429b95d990747875f4c6f47a3b5ac9960dab4b",
		footprintName: "Sea Wrap", anchorID: "", anchorVersion: 0, anchorName: "",
		place: "Sea Wrap", address: "178, moo 1", gers: "3252b44f-ac3a-4c2c-bf12-f7b991a6c5fc",
		match: "same_name_inside",
	},
	"samui-osm-way-1356907003": {
		way: "way/1356907003", version: 2, geometry: "367dae68987dd0a45d27edf436f3789fcb8453e395b5eca8656c60d1a1356845",
		footprintName: "Tops Daily", anchorID: "", anchorVersion: 0, anchorName: "",
		place: "Tops Daily", address: "เลขที่ 24/78 หมู่ที่ 5 ตำบลบ่อผุด อำเภอเกาะสมุย สุราษฎร์ธานี 84320", gers: "bcd10726-2faa-42f7-a4b7-6b3545a0eb1b",
		match: "same_name_near",
	},
	"samui-osm-way-528060844": {
		way: "way/528060844", version: 1, geometry: "f84577bf7817055f638d6f56bd36c8786be74248febf238d04ded4fd6ee1b992",
		footprintName: "", anchorID: "node/5996740589", anchorVersion: 1, anchorName: "La Mer Samui Resort",
		place: "La Mer Samui Resort", address: "146/49 หมู่ที่4 ถนนทวีราษฎร์ภักดี", gers: "067f62b8-0590-4866-b48b-1da5f2fca6f8",
		match: "osm_poi_same_name_inside",
	},
	"samui-osm-way-532567859": {
		way: "way/532567859", version: 1, geometry: "8ea46cf13fd839732a649fa8e6aba0fce6e8bf8d3cb5f540de6fa96d7523c733",
		footprintName: "", anchorID: "node/12525090402", anchorVersion: 1, anchorName: "Samui Beach Residence Hotel",
		place: "Samui Beach Residence Hotel", address: "155/44 Moo 2 Bophut Sub-district Koh Samui, Suratthani, Thailand 84320, Chaweng Walk Street", gers: "bee4abf8-35d0-4ea4-9ba5-0394330744b0",
		match: "osm_poi_same_name_near",
	},
	"samui-osm-way-532747746": {
		way: "way/532747746", version: 1, geometry: "b6254e4b77fdac8b802f382b2c59f6e81fdf619ba8cbe3d181f0129e3813bb27",
		footprintName: "", anchorID: "node/10572348609", anchorVersion: 1, anchorName: "Chaweng Villawee",
		place: "Chaweng Villawee", address: "174 ม.2", gers: "d395d9ae-eb23-4bc9-a1da-b6a98b49ff01",
		match: "osm_poi_same_name_near",
	},
	"samui-osm-way-535135964": {
		way: "way/535135964", version: 1, geometry: "27d8d73695b4b48a4760c2ee59ece33ef155ca070c49819aaaef756ca111a636",
		footprintName: "", anchorID: "node/13323294601", anchorVersion: 1, anchorName: "P&T Hostel",
		place: "P & T Hostel", address: "73/46-47 Bang Rak, Bophut, Suratthani", gers: "4fd66d23-d2d2-4352-b393-717ddcf79035",
		match: "osm_poi_same_name_near",
	},
	"samui-osm-way-528354722": {
		way: "way/528354722", version: 1, geometry: "6b74b743f6c28f3a4b27f44ce979c05db722b2a0c4f6e0bd024ca78de40266bb",
		footprintName: "", anchorID: "node/6357397185", anchorVersion: 1, anchorName: "Wild Tribe Superfood Cafe & Juice Bar",
		place: "Wild Tribe Superfood Cafe & Juice Bar", address: "129/1 Moo 3", gers: "740ff467-e0d3-4492-bcdf-caf32c5bb27c",
		match: "osm_poi_same_name_near",
	},
	"samui-osm-way-1144600396": {
		way: "way/1144600396", version: 2, geometry: "9e8239e5d34624c0e0af9ebd7b96b527f12db691fa7e48dff387438b39debe26",
		footprintName: "Bonny hotel", anchorID: "", anchorVersion: 0, anchorName: "",
		place: "Bonny Hotel", address: "124/119, Had Lamai Rd", gers: "a2664ca9-f38e-4053-abd0-152101b11b74",
		match: "same_name_near",
	},
}
