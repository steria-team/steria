// Original vector art for Steria, drawn on the mockup's 64-point grid.
// Offline rebuild with Node and sharp 0.35.5: node scripts/bird_icons.cjs
// Names and identifiers verified against the eBird taxonomy, 2027-01-02.
// This is an editorial selection of Thai species, not a frequency ranking.
const fs = require('node:fs')
const path = require('node:path')
const sharp = require('sharp')
const out = path.resolve(__dirname, '../internal/birds/artwork')
const drawings = new Map()
const add = (code, name, svg) => {
  if (drawings.has(code)) throw Error(code)
  drawings.set(code, {name, svg})
}

// First five vector paths are the approved artwork from the comparison.
 const ill=(n)=>{
 const cols=[['#0088a9','#04546e','#ed8830','#61d4dc'],['#7a4133','#067584','#fff0d9','#34bfd4'],['#584033','#252420','#966d4b','#efc04c'],['#ecf5fb','#9cb6c4','#fff','#d9e7ef'],['#59564b','#292732','#f7f4ee','#df4850']][n];
 const [a,b,c,d]=cols;
 if(n===3)return '<svg class="natureIcon" viewBox="0 0 64 64"><path d="M29 44v14m7-15-1 16" stroke="#4e574f" stroke-width="2.5"/><path d="M6 47C18 37 29 30 40 32C35 26 26 25 31 14C34 6 45 6 49 12L56 15 44 17C38 15 34 21 41 25C57 38 43 53 30 51L6 47Z" fill="#fff" stroke="#8da4b8" stroke-width="1.3"/><path d="M12 46Q25 29 40 37Q31 48 12 46" fill="#d4e3e9"/><path d="M47 12 64 16H46Z" fill="#433c30"/><circle cx="42" cy="12" r="2" fill="#28281e"/></svg>';
 return '<svg class="natureIcon" viewBox="0 0 64 64"><path d="M32 44 29 53M38 44 36 52" stroke="#a55b29" stroke-width="2.6"/><path d="M10 54 50 51" stroke="#7c5935" stroke-linecap="round" stroke-width="4"/><path d="M23 32 4 51 22 46 33 31" fill="'+b+'"/><path d="M15 43C17 34 23 24 28 20C29 7 48 4 52 18L47 26C47 43 37 53 15 43Z" fill="'+c+'" stroke="white" stroke-width="1.4"/><path d="M15 42Q15 26 29 20C31 5 47 6 52 18L41 23 35 21Z" fill="'+a+'"/><path d="M13 43Q21 23 37 26Q37 40 13 43Z" fill="'+b+'"/><path d="m19 39 14-10-6 8Z" fill="'+d+'"/><path d="m48 16 16 5-17 1Z" fill="'+(n===1?'#bc4638':n===2?'#e1a035':'#253945')+'"/><path d="m37 20 6 3-4 4-7-4Z" fill="white"/><circle cx="44" cy="15.7" r="2.9" fill="white"/><circle cx="44.5" cy="16" r="2" fill="#192539"/>'+(n===4?'<path d="m33 16 7-14 6 11Z" fill="#262631"/><circle cx="40" cy="21" r="3.3" fill="#e03d34"/>':'')+'</svg>';
 };

for (const [index, [code, name]] of [
  ['comkin1', 'Alcedo atthis'],
  ['whtkin2', 'Halcyon smyrnensis'],
  ['commyn', 'Acridotheres tristis'],
  ['litegr', 'Egretta garzetta'],
  ['rewbul', 'Pycnonotus jocosus'],
].entries()) add(code, name, ill(index).replace(/^<svg[^>]*>|<\/svg>$/g, ''))

const ink = '202939', snow = 'fffdfa', ochre = 'eea33a', wood = '7c5935'
const p = (color, d) => '<path fill="#'+color+'" d="'+d+'"/>'
const l = (color, width, d) => '<path fill="none" stroke="#'+color+'" stroke-linecap="round" stroke-linejoin="round" stroke-width="'+width+'" d="'+d+'"/>'
const dot = (color, x, y, r) => '<circle fill="#'+color+'" cx="'+x+'" cy="'+y+'" r="'+r+'"/>'
const eye = (x=44,y=16,ring=snow,r=2.8) =>
  dot(ring,x,y,r)+dot('131d2c',x+.3,y+.1,r*.68)+dot(snow,x+.8,y-.6,.48)
const perch = (feet='a76135') =>
  l(feet,2.5,'M31 42L29 53 M39 43L37 52')+l(wood,4,'M11 54L51 51')
const wing = (dark,light) =>
  p(dark,'M12 44Q19 23 36 25Q41 37 12 44Z')+p(light,'M18 40Q22 31 34 29L28 36Z')
const beak = (color=ink) => p(color,'M48 15L60 19L48 21Z')

// The rounded profile used by the smaller perching birds.
function garden(back, breast, feathers, stripe, face, tail, feet) {
  return perch(feet)+p(feathers,tail||'M22 32L3 49L21 46L32 33Z')+
    p(breast,'M14 42Q17 29 29 21C31 5 53 7 52 20L48 25C47 44 36 53 14 42Z')+
    p(back,'M14 42Q17 28 28 20C31 6 52 6 52 20Q43 24 37 21L31 29Z')+
    wing(feathers,stripe)+face
}
add('eutspa','Passer montanus',garden('97502e','e7d5b3','583b2d','cf8b4c',
  p('eee9da','M30 22Q34 15 42 15L51 21L43 30Z')+
  p(ink,'M46 19L52 19L47 30L42 27Z')+dot('2b272c',37,22,3)+
  l('edd6a4',2,'M24 30L31 32M19 35L26 37')+beak()+eye()))

function dove(back, head, breast, feather, pattern, bill, tail='M21 30L2 48L17 47L30 38Z') {
  return perch('bd6f69')+p(feather,tail)+
    p(breast,'M12 40Q20 30 32 22C39 17 34 10 44 10Q54 10 52 21L48 23C45 30 53 41 39 47Q25 51 12 40Z')+
    p(head,'M29 25C40 19 33 9 44 9Q54 10 52 19L48 24L44 30Z')+
    p(back,'M9 43Q18 27 32 24C41 26 43 42 9 43Z')+
    p(feather,'M8 44L18 35Q27 37 37 29Q34 42 8 44Z')+
    pattern+p(bill,'M49 16L60 21L49 20Z')+eye(46,15,'ffe8bd',2.5)
}
add('rocpig','Columba livia',dove('9cabbb','4a5569','7b889a','445264',
  p('216f6c','M31 24Q41 27 48 20L47 27L39 31Z')+
  p('865583','M38 30L47 27L47 33L42 35Z')+
  l('30394b',3,'M19 32L25 39M25 29L31 36')+dot('ec9a38',46,15,3.2),'4e4850'))
add('zebdov','Geopelia striata',dove('947d6b','a4b9bd','e3b9a1','66554a',
  l('4e4947',1.6,'M33 22L47 25M34 25L47 28M36 28L47 31M32 40L41 43M30 43L38 46')+
  l('ceb9a2',1.3,'M18 35L23 38M22 32L28 36M26 29L33 34'),'5d6773','M25 30L2 52L15 48L30 38Z'))
add('spodov','Spilopelia chinensis',dove('b0836e','c6a49f','e0b29e','795e53',
  p('282837','M30 23L36 18Q40 24 45 26L39 32Z')+
  [[35,23],[38,25],[41,27],[36,27],[39,29]].map(([x,y])=>dot(snow,x,y,1.05)).join('')+
  l('d7af91',1.7,'M17 38L23 34M23 39L31 34'),'383842'))
add('pinpig3','Treron vernans',dove('7a943c','919fb5','b6cb52','365442',
  p('d590a4','M30 24Q39 25 48 21L47 30L36 33Z')+
  p('ed993f','M38 33L47 29Q51 38 43 40L38 38Z')+
  l('f3d55f',2.1,'M14 40Q26 39 36 31'),'acbdad'))
add('magrob','Copsychus saularis',garden('1c2737','f8fbfc','182d43','f4f9ff',
  p('1a293b','M33 20L52 18L47 32L37 34Z')+
  p('f3f8ff','M18 34L34 27L31 33L17 38Z')+beak()+eye(),
  'M26 35L3 19L6 30L23 41Z','54515a'))
const bulbulTail='M26 33L2 50L16 50L33 35Z'
add('yevbul1','Pycnonotus goiavier',garden('645549','f4ebd6','796556','b69973',
  p('f2c82f','M15 42L29 43L25 47Z')+p('f8f2de','M32 19Q38 10 50 15L49 18L32 23Z')+
  p('302b2c','M33 20L49 15L52 20L40 22Z')+beak()+eye(44,18,'ceb89e',2.3),bulbulTail))
add('stebul2','Pycnonotus conradi',garden('85785a','dbcfaf','6a6546','b5a565',
  p('dcc24b','M15 42L30 44L23 47Z')+l('f0dfb2',1.55,'M32 20L39 18M33 23L40 21M35 26L41 24')+
  beak('524936')+eye(44,16,'ebdebb',2.5),bulbulTail))
add('sohbul1','Pycnonotus aurigaster',garden('433d3b','e3dfd6','605b58','aaa59a',
  p('252b33','M30 19Q33 9 28 8L39 10Q49 9 52 18L46 22Z')+
  p('e55434','M15 42L29 43L25 48Z')+beak()+eye(),bulbulTail))
add('barswa','Hirundo rustica',
  p('163453','M24 35L2 59L14 39L2 30L27 32Z')+
  p('133657','M26 37C20 26 22 19 5 4Q25 6 38 29C40 16 48 9 60 5Q52 23 43 35Z')+
  p('296189','M27 30Q24 15 12 9Q29 15 34 31ZM43 29Q48 14 56 10L46 30Z')+
  p('f8e5cd','M15 38L34 28L50 23Q45 43 15 38Z')+
  p('152943','M15 38L35 24Q41 12 51 20L58 23L50 24L41 33L37 29Z')+
  p('c86439','M42 22L51 20L49 26L43 29Z')+eye(46,20,snow,2.1))

// Sunbirds, flowerpeckers and barbets.
function sunbird(crown, throat, mantle, highlight) {
  return perch('5b504e')+p('283744','M23 31L5 52L19 47L30 34Z')+
    p('f4cc34','M16 40Q21 26 30 20L47 21Q45 52 16 40Z')+
    p(crown,'M17 40Q18 28 28 20C29 10 44 6 48 19L43 23L33 23Z')+
    p(throat,'M34 20L48 18L44 34L36 31Z')+
    p(highlight,'M30 17Q35 8 45 15L39 14Z')+
    p(mantle,'M15 43C17 33 24 24 34 25Q35 36 15 43Z')+
    l('b6a65a',1.6,'M21 37L30 30')+
    p('262b34','M45 16Q60 16 62 30Q58 21 45 20Z')+eye(41,17,'fdfae0',2.45)
}
add('olbsun4','Cinnyris ornatus',sunbird('767839','132e5c','645e33','bac459')+
  l('275a9b',1.8,'M39 24L42 29'))
add('pltsun2','Anthreptes malacensis',sunbird('126061','9a4f32','4d5252','3ba78f')+
  p('954a32','M22 30Q27 24 33 25L31 30Z'))
add('scbflo1','Dicaeum cruentatum',garden('242c41','efece4','1a2b3f','415270',
  p('d52b39','M18 32Q26 18 29 15Q39 4 49 14Q34 13 30 24Z')+
  p('d73238','M14 43L21 40L20 44L13 47Z')+p('293443','M49 16L57 21L49 20Z')+eye(),
  'M26 32L9 48L24 44L32 36Z','585052'))
add('swiwhe1','Zosterops simplex',garden('94a334','eaebe2','656e38','bac552',
  p('ecce38','M36 21L52 18L47 29L42 28Z')+p('28331f','M41 18L54 16L48 20L41 21Z')+
  p('28333b','M49 16Q57 16 61 22L49 19Z')+eye(43,17,snow,4.8)+dot(ink,43,17,2.5)+dot(snow,44,16,.8),
  'M25 32L4 46L19 45L33 32Z','5e5744'))
function barbet(head, breast, face, bill='1b2e35') {
  return perch('9b6734')+p('335437','M22 31L5 47L20 46L30 37Z')+
    p(breast,'M13 42L22 24L49 16C55 47 33 54 13 42Z')+
    p(head,'M21 27C19 10 34 5 46 11Q53 14 51 23Q49 32 35 34L27 31Z')+
    face+wing('2f7844','83bc54')+p(bill,'M48 14Q60 15 63 22L50 26L47 21Z')+
    l('6a5d45',1,'M50 21L60 21')+eye(42,17,'fff2ce',2.65)
}
add('copbar1','Psilopogon haemacephalus',barbet('537948','dce8b1',
  p('dd3940','M31 10Q44 4 51 14L38 15Z')+
  p('f8ce48','M28 15L45 12L49 21L45 31L35 28Z')+
  p('25383a','M25 20L42 15L49 17L47 21L34 21L40 24L35 27Z')+
  p('da363c','M35 29L48 30L44 36L37 35Z')+
  l('799451',2,'M34 40L33 44M39 38L38 43M44 37L43 40')))
add('bltbar2','Psilopogon asiaticus',barbet('318894','8ebe5a',
  p('1ca5c4','M29 15Q41 12 49 22L47 30L38 34L32 28Z')+
  p('d93b34','M24 18Q28 5 44 10L49 15L41 16L36 12Z')+
  p('242c35','M28 14L37 11L41 14L36 17Z')+p('d63534','M27 21L35 24L31 28L24 24Z')))

function beeEater(nape,breast,throat,wingColor,tail,streamer) {
  return perch('594536')+
    (streamer?l('263d49',1.7,'M22 39L3 61M24 39L8 61'):'')+
    p(tail,'M27 31L6 50L19 48L35 36Z')+
    p(breast,'M14 43Q18 28 29 20Q41 14 48 22Q43 50 14 43Z')+
    p(nape,'M16 37Q20 22 29 18C32 8 46 7 49 18L38 20L31 27Z')+
    p(throat,'M34 20L49 18L45 29L37 27Z')+
    p('202936','M24 23L41 15L49 15L49 19L33 23ZM32 26L45 28L43 31L36 30Z')+
    p(wingColor,'M12 44Q18 27 34 25Q34 37 12 44Z')+
    l('b2d64b',1.8,'M20 37L30 30')+
    p(ink,'M47 15Q58 16 63 24L56 20L46 19Z')+eye(42,17,'ecb44f',2.25)
}
add('grnbee3','Merops orientalis',beeEater('a5ae47','8dc244','37c7b5','529843','319273',true))
add('btbeat1','Merops philippinus',beeEater('837947','48b19a','ce6236','448548','1765ac',true)+
  p('f4cf4e','M36 22L49 19L46 23L40 24Z'))
add('chbeat1','Merops leschenaulti',beeEater('b75b2b','89bb55','f8ca39','388c57','337d70',false)+
  p('b65329','M32 22L37 24L43 29L36 27Z'))
add('indrol3','Coracias affinis',garden('417380','966950','224979','38bee1',
  p('23729c','M30 19Q29 9 43 10Q36 14 35 22Z')+
  p('915834','M34 21L52 17L47 29L41 33Z')+
  l('efd9bc',1.3,'M40 24L41 28M44 23L45 27')+
  p('203342','M47 14Q59 14 62 22L49 21Z')+eye(43,16),
  'M24 34L3 45L10 51L33 37Z','5a4d47')+p('239bb5','M6 44L12 41L17 46L11 49Z'))

// Large forest birds. The casque, rectrices and eye colours distinguish species.
function hornbill(great) {
  const bill=great?'f5b430':'f4e0a5'
  return perch('595c5f')+
    p('222936','M24 29L1 50L11 55L33 36Z')+
    p(snow,'M7 44L13 39L21 45L14 52Z')+
    p(snow,'M12 41L28 25L41 29C43 47 30 52 12 41Z')+
    p('1c2633','M12 38L20 22Q19 9 32 9Q43 10 44 23L37 35L23 35Z')+
    p('364658','M8 44Q12 28 29 26Q32 37 8 44Z')+
    p(snow,'M11 39L17 33L24 38L19 41Z')+
    (great?p('f8d675','M17 27Q18 11 31 9L34 12L28 22L35 32L25 31Z'):
      p(snow,'M30 22L38 21L37 25L32 27Z'))+
    p(bill,'M36 12Q61 9 63 33Q55 23 39 24L36 20Z')+
    (great?p('eda22c','M31 12Q29 6 35 5L53 4L51 12L57 17L38 15Z')+
      p('232a31','M32 6L39 10L40 14L34 13Z')+p('e1712b','M39 21L57 22L61 28L42 25Z'):
      p('f8e5ad','M33 13L37 6Q45 5 50 14Z')+p('222d36','M44 7L49 9L53 15L47 14Z')+
      p('37333a','M57 19Q62 22 63 33L57 26Z'))+
    l('8c672f',1.25,'M41 20Q51 19 59 25')+eye(33,17,great?'e2773e':'a5dbe9',2.75)
}
add('orphor1','Anthracoceros albirostris',hornbill(false))
add('grehor1','Buceros bicornis',hornbill(true))
add('redjun','Gallus gallus',
  l('817960',2.5,'M32 42L29 56H35M41 43L40 56H46')+
  p('193f45','M25 36Q6 12 3 33C0 12 19 10 25 27Q18 7 4 17C12 1 29 12 31 32Z')+
  p('275d57','M24 36Q7 20 4 43Q1 26 15 26Z')+
  p('253842','M15 31Q29 34 35 21L51 26C52 49 29 61 15 31Z')+
  p('b35121','M19 31C27 23 35 23 41 34L35 43L26 41Z')+
  p('e4942b','M27 27Q35 22 38 15L49 16L51 32L46 30L44 35L40 29L38 34L34 28Z')+
  p('c32a23','M37 19L35 10L39 12L42 4L45 10L50 6L53 13L51 18Q56 28 50 26L46 20Z')+
  p('e34a2f','M40 12Q52 11 53 18L46 22L40 20Z')+p('edbf56','M50 15L59 19L50 20Z')+
  p('274e4e','M20 36L36 35L32 42L24 40Z')+eye(47,15,'ffdc81',2.4))

function longbird(back,chest,wingColor,shine,bill,iris,tail,extra='') {
  return perch('535364')+p(back,tail)+
    p(chest,'M16 39Q20 28 30 23Q36 9 49 17L48 29Q43 55 16 39Z')+
    p(back,'M18 36Q23 26 30 20Q34 6 46 11Q53 14 51 21L46 25L35 23Z')+
    p(wingColor,'M13 42Q17 27 32 24Q41 30 32 36L21 41Z')+
    p(shine,'M18 39L32 29L28 36Z')+extra+bill+eye(44,16,iris,2.65)
}
const longTail='M25 32L2 53L11 54L33 37Z'
add('grecou1','Centropus sinensis',longbird('242839','1c2733','ab4826','e07839',
  p(ink,'M49 14Q61 14 61 23L57 20L48 20Z'),'e55345',longTail,
  p('bd5529','M16 36Q17 24 32 23L37 30L30 28Z')))
add('asikoe2','Eudynamys scolopaceus',longbird('26394c','1c2a40','30495b','477080',
  p('bed2a9','M49 14Q60 14 61 20L49 21Z'),'e44835','M23 31L2 51L6 55L31 38Z',
  p('215968','M33 18L39 23L47 23L43 26Z')))
add('labcro1','Corvus macrorhynchos',longbird('24303e','202533','384352','657486',
  p('171d27','M46 12Q60 12 63 22Q60 20 58 21L48 22Z')+l('687382',1.1,'M50 18L60 19'),
  'a5b1bd','M19 33L3 46L15 48L32 37Z',p('162330','M33 18L48 19L47 28L43 27L41 31L37 26Z')))
add('bladro1','Dicrurus macrocercus',longbird('192936','1c3347','2d4557','496777',
  p(ink,'M48 15Q57 14 59 21L55 19L48 21Z'),'d59459',
  'M23 32Q9 43 3 31Q3 44 14 44Q7 51 6 60Q16 49 31 38Z',dot(snow,47,21,1.45)))
add('grtdro1','Dicrurus paradiseus',
  l('243545',1.55,'M24 36Q6 42 6 50M23 35Q16 50 15 56')+
  p('283f52','M7 46Q0 49 5 59Q11 53 7 46ZM15 53Q9 58 16 63Q21 57 15 53Z')+
  longbird('162a39','253a4f','345268','468288',beak(),'da8362','M23 29L9 39L20 42L30 34Z',
    p('1e3240','M36 14Q39 4 50 6L45 8L53 10L46 14Z')))
add('blnori1','Oriolus chinensis',longbird('e8b719','ffe03e','223344','f5c838',
  p('d3735a','M48 15L62 19L49 21Z'),'f6ca58','M24 31L3 45L8 50L31 37Z',
  p('252e36','M26 23L30 17Q36 20 47 14L51 15L49 20L35 24Z')))
add('asgsta1','Aplonis panayensis',longbird('153833','18353a','29514d','579078',beak(),'e94431',
  'M24 32L4 46L16 47L32 37Z',p('215547','M32 16Q38 10 45 12L39 13Z')))

// Waders in profile. Legs and toes stay clear of the body at small sizes.
function legPair(color, y, step=0, width=2.2) {
  return l(color,width,'M28 '+y+'L26 57L32 58M35 '+y+'L'+(36+step)+' 55L'+(41+step)+' 55')
}
const heronBody='M5 43C14 32 21 29 34 30C27 22 24 13 34 8Q41 4 47 12L46 16C38 14 32 16 39 23C55 36 45 48 30 47Z'
function heron(body, wingColor, bill, marks, legs='4c5353') {
  return legPair(legs,39,0,2.4)+p(body,heronBody)+l('859ba8',1.25,heronBody)+
    p(wingColor,'M9 43Q21 25 38 35Q31 45 9 43Z')+
    p(bill,'M44 11L63 15L44 16Z')+marks+eye(40,11.5,'f4c84c',2.1)
}
add('greegr','Ardea alba',heron('fffefd','e4eef1','f4ae2d',
  l('bfd1d9',1.5,'M33 30Q25 21 30 14M17 42L29 37')+p('9bb965','M38 13L46 11L46 15Z')))
add('categr2','Ardea coromanda',
  legPair('754d3e',39,2)+
  p('f6f2e3','M6 44Q15 29 30 27Q26 10 42 12L49 18L44 24Q57 49 29 48Z')+
  l('a5a299',1.2,'M6 44Q15 29 30 27Q26 10 42 12L49 18L44 24Q57 49 29 48Z')+
  p('e9a661','M25 30Q31 27 29 22Q27 10 41 10L49 17L39 16L37 27L49 36L45 44L35 33Z')+
  p('e0e6e7','M10 43Q22 26 39 35Q29 45 10 43')+p('e39925','M44 17L61 20L44 22Z')+
  eye(40,16,'f8d474',2.2))
add('chpher1','Ardeola bacchus',
  legPair('a68d3a',39,1)+p('f1f0de','M6 44Q16 28 31 28Q26 12 41 12L47 20L45 27Q58 49 27 48Z')+
  p('883c2b','M22 31Q30 25 28 21Q29 10 42 12L47 19L41 23Q55 32 45 42L38 34Z')+
  p('303342','M5 43Q15 26 30 28Q41 29 39 36L23 42Z')+
  p('dea83c','M43 16L62 20L43 21Z')+p(ink,'M55 18L62 20L55 21Z')+eye(40,16,'ffe45c',2.2))
add('graher1','Ardea cinerea',heron('edeff0','657e91','e39833',
  p('263443','M20 17Q28 8 39 9L45 12L36 12Z')+
  p('424c59','M8 42Q17 36 24 37L19 44Z')+
  l('334254',1.7,'M34 21L39 27M39 31L42 37M36 32L39 37')))
add('whbwat1','Amaurornis phoenicurus',
  legPair('bc8b3e',41,6)+p('ae5633','M13 30L5 25L10 42L25 45Z')+
  p('f4f4e8','M12 38Q27 25 34 18C39 9 50 13 52 21C52 43 33 56 12 38Z')+
  p('394858','M7 26L19 29Q23 23 33 18Q42 6 51 17Q40 13 36 27Q36 39 14 42Z')+
  p('526575','M13 36Q21 22 34 28Q31 39 13 36Z')+
  p('b8bd35','M49 18L61 22L49 23Z')+dot('cc4438',49,18,2.1)+eye(44,18,'d76336',2.3))

function shoreBird(body,wingColor,legs,bill,marks) {
  const outline='M6 32Q16 22 30 23Q34 20 35 14Q42 8 49 16L49 21L44 24Q45 42 17 37Z'
  return legs+p(body,outline)+l('a1afb5',1.1,outline)+
    p(wingColor,'M3 33Q16 22 29 23Q40 30 21 34Z')+bill+marks
}
add('bkwsti','Himantopus himantopus',shoreBird('fffefa','243444',legPair('dd6771',32,7,2.25),
  p('222933','M47 15L64 17L47 18Z'),p('333e48','M32 21L35 13Q39 8 46 13L39 15Z')+
  eye(43,16,'c4563d',2.05)))
add('rewlap1','Vanellus indicus',shoreBird('f8f4e7','766348',legPair('e4ac38',34,2,2.4),
  p('d5442c','M47 16L57 20L47 20Z')+p(ink,'M54 18L59 20L54 21Z'),
  p('222c33','M33 20Q36 7 47 12L50 18L44 23L44 31L38 34L35 24Z')+
  p(snow,'M32 18L41 22L35 24L29 23Z')+p('bf3b2a','M42 15L50 13L49 20L43 18Z')+
  eye(42,16,'ea5030',2.3)))
add('comsan','Actitis hypoleucos',
  '<g transform="translate(0 7)">'+shoreBird('f9f6ec','85765f',
    l('8c8e5d',2.3,'M26 33L25 46L32 47M33 34L41 46L47 45'),
    p(ink,'M48 15L63 18L48 19Z'),
    p('897b69','M28 23L35 13Q42 7 49 15L43 15L39 20L44 23L43 29L35 27Z')+
    p(snow,'M34 17L43 13L49 15L37 18Z')+l('c6b390',1.6,'M17 29L25 26M21 31L29 28')+
    eye(43,17,'f8ecd5',2.3))+'</g>')
add('lewduc1','Dendrocygna javanica',
  l('91bcc9',2.8,'M5 48Q16 45 26 48T54 48M17 54Q29 52 38 54')+
  p('af572c','M5 29Q18 35 33 30Q34 22 32 16Q34 6 46 10L52 16L45 22C42 29 57 41 39 46C23 50 12 45 5 29Z')+
  p('d79a63','M31 31Q34 20 32 16Q34 6 46 10L52 16L45 22L49 34Z')+
  p('633f2d','M32 17Q31 6 43 8L49 12L40 12Z')+
  p('513931','M5 29L15 30Q30 24 37 37Q24 43 13 38Z')+
  l('956038',2,'M17 34L24 32M24 36L30 34')+
  p('3c4044','M49 14L60 18L60 21L48 19Z')+eye(44,15,'fee07d',2.3))
add('litcor1','Microcarbo niger',
  l('4c4841',2.8,'M29 42L28 55H36M36 40L35 53H41')+
  p('232e39','M2 51L17 37Q22 28 32 29Q38 23 34 15Q34 7 45 9Q51 15 46 19C40 24 54 40 39 46L20 44Z')+
  p('40505d','M11 45Q17 28 32 31L35 36Q27 43 11 45Z')+
  l('677680',1.4,'M20 39L27 34M26 39L31 35')+
  p('9e9673','M45 11Q62 10 60 17L58 15L46 16Z')+
  p('e4cf95','M41 16L48 15L44 20L40 19Z')+eye(42,12,'81b9a3',2.2))

// Raptors with a hooked maxilla and contrasting primaries.
function eagle(coverts,primaries,bill,sea) {
  return perch('e1a53b')+
   p(sea?'e3e5df':primaries,'M23 31L3 48L15 49L30 39Z')+
   p(sea?'f8f8f2':coverts,'M14 40Q16 25 31 20Q48 12 49 25Q51 56 14 40Z')+
   p('fffdf5','M23 23L30 15Q33 5 47 10L52 16L48 21L49 34L43 31L42 34L35 30L30 31Z')+
   l('9fa9af',1.25,'M24 23L30 15Q33 5 47 10L52 16L48 21L49 34')+
   p(coverts,'M10 44Q14 27 26 23Q37 22 40 36Q29 45 10 44Z')+
   p(primaries,'M5 46L17 34L33 36L24 42L21 41L18 45Z')+
   l(sea?'98a9b8':'d48853',1.9,'M19 33L25 29M25 34L30 30M31 36L35 32')+
   p(bill,'M49 14Q64 14 58 26L55 21L49 20L46 18Z')+
   p('393a38','M54 15Q64 16 58 26L55 21L56 19Z')+
   eye(43,16,'e8a935',2.7)+l('65503a',1.7,'M38 12L47 14')
}
add('brakit1','Haliastur indus',eagle('ad4e2b','693829','dfb65c',false)+
  l('b3a292',1.1,'M39 22L40 26M43 23L44 27M35 20L36 23'))
add('wbseag1','Icthyophaga leucogaster',eagle('607082','303d4f','717c88',true))

function kingfisher(crown,chest,back,bill,marks) {
  return perch('b54c34')+p(back,'M19 33L5 48L22 44L28 33Z')+
   p(chest,'M12 43Q15 31 24 23L41 13L47 22Q47 55 12 43Z')+
   p(crown,'M14 28L19 20C21 6 44 3 49 17L45 22L35 25L27 23Z')+
   marks+p(back,'M10 43Q15 25 29 26Q40 30 30 37L22 41Z')+
   p('57c4cd','M16 39L29 29L25 36Z')+
   p(bill,'M44 14L63 20L44 23Z')+eye(39,15.5,'fffcea',2.75)
}
add('colkin1','Todiramphus chloris',kingfisher('198c99','f5f5ef','1c7196','263644',
  p('fefdfa','M18 22L37 24L44 20L45 25L27 28Z')+
  p('253841','M22 20L40 14L46 17L40 21Z')+p('f5faf7','M30 13L37 11L33 14Z')))
add('blckin1','Halcyon pileata',kingfisher('212b3a','cf813b','2f5296','d44437',
  p('faf7ed','M18 22L35 23L45 19L46 29L34 31Z')+
  p('1d303d','M16 26L27 28L23 33L15 32Z')))
add('stbkin1','Pelargopsis capensis',kingfisher('88786b','e9ad59','167e91','ce3d31',
  p('f8ce7a','M17 20L40 22L45 20L44 28L20 28Z'))+
  p('e14b36','M43 13L64 20L43 24Z')+l('ad3727',1.1,'M44 19L61 20'))

async function render() {
  fs.mkdirSync(out,{recursive:true})
  const catalog = {}
  for (const [code, {name,svg}] of drawings) {
    // A narrow neutral contour keeps pale bellies and dark feathers
    // readable on both map styles. Preserve the five reference drawings.
    const edge = Object.keys(catalog).length < 5 ? '' :
      '<g stroke="#95aebd" stroke-width="1.5" stroke-linejoin="round" opacity=".82">'+svg+'</g>'
    const vector = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="512" height="512">'+edge+svg+'</svg>'
    await sharp(Buffer.from(vector)).resize(192,192).png({compressionLevel:9}).toFile(path.join(out, code+'.png'))
    catalog[code]=name
  }
  if (Object.keys(catalog).length !== 50) throw Error('Expected 50 illustrations')
  fs.writeFileSync(path.join(out,'catalog.json'), JSON.stringify(catalog,null,2)+'\n')
}

render().catch(e=>{console.error(e);process.exitCode=1})
