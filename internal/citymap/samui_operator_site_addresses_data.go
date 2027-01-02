package citymap

// Three individually reviewed operator-published site addresses, separate
// from the 13 previous Overture observations. TAT was a discovery lead only;
// the literal addresses below are from the linked operator pages. No bulk
// TAT redistribution and no claimed operator-site license.
// Evidence SHA-256 ca6ab5acdbe7c57232ee3a580dd56e6520639879bfea0cb9f263a086e7769858.
var samuiOperatorSiteAddresses = map[string]samuiSiteAddress{
	"samui-osm-way-532746442": {
		way: "way/532746442", version: 1, geometry: "d6c03ae84fc2b06af49a6f18e8012bb0227ad980083a1d1699988772ece8b8d1",
		footprintName: "", anchorID: "node/12516143255", anchorVersion: 1, anchorName: "Chaweng Bliss Bungalow", anchorReason: "unique_public_poi_inside",
		place: "Chaweng Bliss Bungalow", address: "17/37 Chaweng Beach, Koh Samui District, Surat Thani 84320",
		operatorURL: "https://www.chawengbliss.com/contact.php", operatorTitle: "Chaweng Bliss Bungalow — официальный сайт",
		operatorSourceID: "chaweng-bliss-operator-contact", match: "operator_osm_poi_inside",
	},
	"samui-osm-way-1232532293": {
		way: "way/1232532293", version: 1, geometry: "5f14f27c02714e2b68738716a441f6250ba54a77f778917dd560821f27d1e841",
		footprintName: "First Bungalow Beach Resort", anchorID: "way/1232532293", anchorVersion: 1, anchorName: "First Bungalow Beach Resort", anchorReason: "explicit_named_public_footprint",
		place: "First Bungalow Beach Resort", address: "4/6 Moo 3 Chaweng Beach, Bophut, Koh Samui, Suratthani 84320 Thailand",
		operatorURL: "https://www.firstbungalowsamui.net/contact.html", operatorTitle: "First Bungalow Beach Resort — официальный сайт",
		operatorSourceID: "first-bungalow-operator-contact", match: "operator_osm_named_footprint",
	},
	"samui-osm-way-528060872": {
		way: "way/528060872", version: 2, geometry: "828a5346dfdc91dbd9af98aed20d5fe2048d802bfb0474478e5f02c3f18315d8",
		footprintName: "", anchorID: "node/1561597753", anchorVersion: 4, anchorName: "Crystal Bay Beach Resort", anchorReason: "unique_public_poi_inside",
		place: "Crystal Bay Beach Resort", address: "205 Moo 4, Had Thongtakian, Lamai, Amphoe Ko Samui, 84310",
		operatorURL: "https://crystalbaysamui.com/beachresort/about.php", operatorTitle: "Crystal Bay Beach Resort — официальный сайт",
		operatorSourceID: "crystal-bay-operator-about", match: "operator_osm_poi_near",
	},
}
