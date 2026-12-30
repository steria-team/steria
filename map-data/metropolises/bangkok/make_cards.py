"""Create a manually sourced, separate landmark-card index; no network."""
import json,gzip,pathlib
out=pathlib.Path('out')
f={x['id']:x for x in json.load(gzip.open(out/'bangkok.geojson.gz'))['features']}
# Own concise factual summaries; links to evidence, no copied descriptions or media.
rows=[
('way-231293478','Grand Postal Building','building','historic_architecture',{'construction_start':1935,'construction_completion':1939,'original_use':'Post and telegraph headquarters'},'https://www.thailandpost.co.th/index.php?addon=article&language=en&page=article_detail&topic_id=2746','Thailand Post'),
('way-231405193','Old Customs House','building','historic_architecture',{'construction_completion':1888,'architect':'Joachim Grassi','original_use':'Custom House'},'https://www.langhamhospitalitygroup.com/en/media/latest-news/the-langham-cleared-for-arrival-at-bangkoks-old-custom-house/','Langham Hospitality Group'),
('relation-20710624','National Gallery','building','historic_architecture',{'original_use':'Royal Thai Mint','current_use':'Art gallery'},'https://www.tourismthailand.org/attraction/national-gallery-museum','Tourism Authority of Thailand'),
('way-23482988','Phra Sri Rattana Chedi','building','historic_architecture',{'construction_completion':1855,'original_use':'Buddhist relic stupa'},'https://www.royalgrandpalace.th/en/discover/architecture/1/phra-sri-rattana-chedi','Royal Grand Palace'),
('way-1434802191','Rattanakosin Exhibition Hall','building','cultural_landmark',{'current_use':'Rattanakosin history and culture exhibitions'},'https://www.tourismthailand.org/Attraction/rattanakosin-exhibition-hall','Tourism Authority of Thailand'),
('way-1232425783','Haroon Mosque','site','religious_landmark',{'site_founded':1828,'current_use':'Mosque'},'https://tourismproduct.tourismthailand.org/wp-content/uploads/2024/06/Mosque-Tour-Ebook-EN_Vers_FINAL-1.pdf#page=9','Tourism Authority of Thailand'),
('way-245676490','Holy Rosary Church','building','historic_architecture',{'architectural_style':'Gothic Revival'},'https://www.nara.accu.or.jp/img/report/report2025.pdf#page=41','ACCU conservation report'),
('way-205637198',"The Queen’s Gallery",'organization','cultural_landmark',{'organization_opened':2003,'former_use':'Bank branch and musical art centre'},'https://www.tourismthailand.org/Attraction/the-queen-s-gallery','Tourism Authority of Thailand'),
('way-1466799252','Sunthorn Phu Museum','site','cultural_landmark',{'current_use':'Museum about poet Sunthorn Phu, within Wat Thepthidaram'},'https://www.tourismthailand.org/attraction/wat-thepthidaram','Tourism Authority of Thailand'),
('way-680735864','ICONSIAM','site','modern_architecture',{'site_opened':2018,'current_use':'Mixed-use riverside commercial complex'},'https://www.prnewswire.com/news-releases/thailands-largest-commercial-property-development-iconsiam-opens-with-dazzling-us30-million-launch-300747408.html','ICONSIAM opening announcement'),
]
cards=[]
for suffix,en,scope,kind,fields,url,publisher in rows:
 key='bangkok-osm-'+suffix;p=f[key]['properties']; assert p['tags'].get('wikidata')
 cards.append({'id':'bangkok-landmark-'+suffix,'name_en':en,'name_th':p['tags'].get('name:th'),'scope':scope,'kind':kind,'related_footprint_id':key,'link_semantics':'mapped physical building' if scope=='building' else 'related mapped feature, not identical to entire site or organization','wikidata':p['tags']['wikidata'],'district_id':p['district_id'],'claims':{k:{'value':v,'source_url':url,'publisher':publisher} for k,v in fields.items()}})
(out/'bangkok-landmark-cards.json').write_text(json.dumps({'version':1,'city':'bangkok','geometry_license':'ODbL-1.0','attribution':'© OpenStreetMap contributors; individual factual sources cited','cards':cards},ensure_ascii=False,sort_keys=True,separators=(',',':'))+'\n')
