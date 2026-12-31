// Research-only synthetic fixtures. No network, files or media; metric planar coordinates.
// Run: node doc/msk-street-photo-geometry-v1.js
// A review candidate is NOT a photo, permission, or confirmed facade.
function fixturesV1(){
const C=1e-8;
const rad=d=>d*Math.PI/180, bearing=(c,p)=>(Math.atan2(p[0]-c[0],p[1]-c[1])*180/Math.PI+360)%360;
const dist=(a,b)=>Math.hypot(a[0]-b[0],a[1]-b[1]);
const delta=(a,b)=>Math.abs((a-b+540)%360-180);
const cross=(a,b)=>a[0]*b[1]-a[1]*b[0];
const sub=(a,b)=>[a[0]-b[0],a[1]-b[1]];
const edges=poly=>poly.flatMap(r=>r.map((a,i)=>[a,r[(i+1)%r.length]]));
const rect=(x,y,w,h)=>[[[x,y],[x+w,y],[x+w,y+h],[x,y+h]]];
const inRing=(c,r)=>{let hit=false;for(let i=0,j=r.length-1;i<r.length;j=i++){let a=r[i],b=r[j];if((a[1]>c[1])!==(b[1]>c[1])&&c[0]<(b[0]-a[0])*(c[1]-a[1])/(b[1]-a[1])+a[0])hit=!hit;}return hit;};
const inside=(c,p)=>inRing(c,p[0])&&!p.slice(1).some(r=>inRing(c,r));
function ray(c,p,a,b){let d=sub(p,c),s=sub(b,a),q=sub(a,c),den=cross(d,s);if(Math.abs(den)<C)return null;let t=cross(q,s)/den,u=cross(q,d)/den;return t>=-C&&u>=-C&&u<=1+C?t*dist(c,p):null;}
function first(c,p,buildings){let hits=[];for(let b of buildings){let ds=edges(b.poly).map(([a,z])=>ray(c,p,a,z)).filter(x=>x!==null);if(ds.length)hits.push({id:b.id,d:Math.min(...ds)})}hits.sort((a,b)=>a.d-b.d||a.id.localeCompare(b.id));return hits;}
function classify(target, buildings,cam,{maxDistance=80,minWidth=2,minAngle=4,tie=0.6}={}){
let {pos,heading,fov,accuracy,headingError,panorama=false}=cam;
if(!Array.isArray(pos)||pos.length!==2||!pos.every(Number.isFinite)||!Number.isFinite(accuracy)||accuracy<0||accuracy>10||(!panorama&&(!Number.isFinite(headingError)||headingError<0||headingError>30))||(!panorama&&(!Number.isFinite(heading)||!Number.isFinite(fov)||fov<=0||fov>180)))return {state:"metadata_unknown"};
let perturb=[[0,0],[1,0],[-1,0],[0,1],[0,-1],[Math.SQRT1_2,Math.SQRT1_2],[-Math.SQRT1_2,Math.SQRT1_2],[Math.SQRT1_2,-Math.SQRT1_2],[-Math.SQRT1_2,-Math.SQRT1_2]].map(a=>[pos[0]+a[0]*accuracy,pos[1]+a[1]*accuracy]);
if(perturb.some(c=>buildings.some(b=>inside(c,b.poly))))return {state:"camera_in_or_near_footprint"};
let robust=0,possible=0,dirCount=0,blocked=0,ambiguous=0,near=0,best=null;
for(let [a,b] of edges(target.poly)){
 let length=dist(a,b),n=Math.max(1,Math.ceil(length/0.5));let count=0,run=0,maxRun=0,firstPoint=null,lastPoint=null;
 for(let i=0;i<n;i++){
 let t=(i+0.5)/n,p=[a[0]+t*(b[0]-a[0]),a[1]+t*(b[1]-a[1])];
 let judgments=perturb.map(c=>{
 let d=dist(c,p);if(d>maxDistance||d<1)return "far";let h=delta(heading||0,bearing(c,p));
 if(!panorama&&h>fov/2+headingError)return "out";
 let hs=first(c,p,buildings),h0=hs[0];if(!h0||h0.id!==target.id)return (hs[1]&&hs[1].id===target.id&&hs[1].d-h0.d<=tie)?"tie":"blocked";
 if(hs[1]&&hs[1].d-h0.d<=tie)return "tie";
 if(Math.abs(h0.d-d)>tie)return "backface";
 if(!panorama&&h>fov/2-headingError)return "edge";
 return "yes";});
 if(judgments.some(x=>x!=="far"))near++;
 if(judgments.some(x=>["yes","edge","tie","blocked","backface"].includes(x)))dirCount++;
 if(judgments.includes("blocked"))blocked++;
 if(judgments.includes("tie"))ambiguous++;
 if(judgments.some(x=>x==="yes"||x==="edge"))possible++;
 if(judgments.every(x=>x==="yes")){robust++;count++;run++;if(run>maxRun){maxRun=run;firstPoint=[a[0]+(i-run+0.5+1)/n*(b[0]-a[0]),a[1]+(i-run+0.5+1)/n*(b[1]-a[1])];lastPoint=p;}}
 else run=0;
 }
 if(maxRun&&firstPoint&&lastPoint){let width=maxRun*length/n,angle=delta(bearing(pos,firstPoint),bearing(pos,lastPoint));if(!best||angle>best.angle)best={width,angle,count};}
}
let state=best&&best.width>=minWidth&&best.angle>=minAngle?"review_candidate":robust||possible||ambiguous?"ambiguous":!near?"outside_radius":!dirCount?"outside_fov":blocked?"occluded":"no_frontage";
return {state,robust,possible,ambiguous,blocked,best};
}
const target={id:"T",poly:rect(-5,10,10,10)};
const base={pos:[0,0],heading:0,fov:70,accuracy:0,headingError:3};
const fixtures=[
["visible square",target,[],base,"review_candidate"],
["opposite direction",target,[],{...base,heading:180},"outside_fov"],
["full blocker",target,[{id:"N",poly:rect(-10,3,20,4)}],base,"occluded"],
["partial blocker",target,[{id:"N",poly:rect(-1.2,4,2.4,3)}],base,"review_candidate"],
["same geometry duplicate",target,[{id:"N",poly:target.poly}],base,"ambiguous"],
["narrow field",target,[],{...base,heading:45,fov:30,headingError:5},"ambiguous"],
["unknown heading",target,[],{pos:[0,0],fov:70},"metadata_unknown"],
["360 panorama",target,[],{pos:[0,0],accuracy:0,panorama:true},"review_candidate"],
["inside footprint",target,[],{...base,pos:[0,15]},"camera_in_or_near_footprint"],
["far",target,[],{...base,pos:[0,-100]},"outside_radius"],
["tiny sliver",target,[{id:"N",poly:rect(-10,2,9.95,4)},{id:"M",poly:rect(.05,2,9.95,4)}],base,"occluded"],
["concave courtyard", {id:"T",poly:[[[0,10],[10,10],[10,20],[0,20]],[[2,12],[2,18],[8,18],[8,12]]]}, [], {...base,pos:[5,15],panorama:true},"review_candidate"],
["uncertainty around corner",target,[],{...base,pos:[5,9.5],accuracy:1},"camera_in_or_near_footprint"],
["unknown GPS uncertainty",target,[],{pos:[0,0],heading:0,fov:70,headingError:3},"metadata_unknown"],
["unknown heading uncertainty",target,[],{pos:[0,0],heading:0,fov:70,accuracy:1},"metadata_unknown"],
["180 heading wrap",target,[],{...base,heading:359},"review_candidate"]
];
return fixtures.map(([name,t,others,cam,want])=>({name,want,...classify(t,[t,...others],cam)}));

}
const results=fixturesV1();
for(const r of results) console.log(JSON.stringify(r));
const failed=results.filter(r=>r.state!==r.want);
console.log(`synthetic ${results.length-failed.length}/${results.length} passed`);
if(failed.length) process.exitCode=1;
