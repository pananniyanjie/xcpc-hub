import{i as $e,r as b,H as le,G as Z,p as z,v as F,x as a,R as ue,k as O,u as ge,W as U,K as Be,J as Fe,_ as $,a4 as be,F as Pe,a6 as Te,B as T,z as j,y as De,$ as Ee,a5 as ve,L as ne,ae as Ve,a0 as He}from"./vendor-vue-BrVSPh_X.js";import{_ as Ue}from"./xcpc-logo-CjdzxG7d.js";import{s as re,a as ae}from"./screenAuth-C_gFDsL7.js";import{I as se}from"./Input-DRG-TV_c.js";import{d as Me,a7 as fe,p as N,Z as D,q as R,s as M,ae as de,f as ce,$ as xe,aa as pe,v as W,i as Ae,e as Q,a2 as Le,j as K,m as E,l as we,an as Ce,o as Se,a6 as Y,al as Ne,M as he,a as ie}from"./index-CCAUIsME.js";import{u as _e}from"./use-merged-state-BJuPg9ML.js";import{S as Ge}from"./Switch-79qCAt5K.js";import{u as Ke}from"./contest-CNRFO4hd.js";import{u as qe}from"./realtime-BhPsKKnj.js";import{M as je}from"./monitor-Db21QnCQ.js";import{S as We}from"./settings-CkaF9Q-C.js";import{_ as Oe}from"./_plugin-vue_export-helper-DlAUqK2U.js";import"./Suffix-D9QZkuUN.js";import"./enums-BDB4X6dq.js";import"./notify-BQQaDFHo.js";import"./createLucideIcon-ktP9BgNB.js";var Je={radioSizeSmall:"14px",radioSizeMedium:"16px",radioSizeLarge:"18px",labelPadding:"0 8px",labelFontWeight:"400"};function Xe(t){const{borderColor:o,primaryColor:n,baseColor:i,textColorDisabled:d,inputColorDisabled:f,textColor2:p,opacityDisabled:m,borderRadius:v,fontSizeSmall:g,fontSizeMedium:u,fontSizeLarge:y,heightSmall:w,heightMedium:_,heightLarge:C,lineHeight:k}=t;return{...Je,labelLineHeight:k,buttonHeightSmall:w,buttonHeightMedium:_,buttonHeightLarge:C,fontSizeSmall:g,fontSizeMedium:u,fontSizeLarge:y,boxShadow:`inset 0 0 0 1px ${o}`,boxShadowActive:`inset 0 0 0 1px ${n}`,boxShadowFocus:`inset 0 0 0 1px ${n}, 0 0 0 2px ${fe(n,{alpha:.2})}`,boxShadowHover:`inset 0 0 0 1px ${n}`,boxShadowDisabled:`inset 0 0 0 1px ${o}`,color:i,colorDisabled:f,colorActive:"#0000",textColor:p,textColorDisabled:d,dotColorActive:n,dotColorDisabled:o,buttonBorderColor:o,buttonBorderColorActive:n,buttonBorderColorHover:o,buttonColor:i,buttonColorActive:i,buttonTextColor:p,buttonTextColorActive:n,buttonTextColorHover:n,opacityDisabled:m,buttonBoxShadowFocus:`inset 0 0 0 1px ${n}, 0 0 0 2px ${fe(n,{alpha:.3})}`,buttonBoxShadowHover:"inset 0 0 0 1px #0000",buttonBoxShadow:"inset 0 0 0 1px #0000",buttonBorderRadius:v}}const ye={common:Me,self:Xe};var Ye=N("radio",`
 line-height: var(--n-label-line-height);
 outline: none;
 position: relative;
 user-select: none;
 -webkit-user-select: none;
 display: inline-flex;
 align-items: flex-start;
 flex-wrap: nowrap;
 font-size: var(--n-font-size);
 word-break: break-word;
`,[D("checked",[R("dot",`
 background-color: var(--n-color-active);
 `)]),R("dot-wrapper",`
 position: relative;
 flex-shrink: 0;
 flex-grow: 0;
 width: var(--n-radio-size);
 `),N("radio-input",`
 position: absolute;
 border: 0;
 width: 0;
 height: 0;
 opacity: 0;
 margin: 0;
 `),R("dot",`
 position: absolute;
 top: 50%;
 left: 0;
 transform: translateY(-50%);
 height: var(--n-radio-size);
 width: var(--n-radio-size);
 background: var(--n-color);
 box-shadow: var(--n-box-shadow);
 border-radius: 50%;
 transition:
 background-color .3s var(--n-bezier),
 box-shadow .3s var(--n-bezier);
 `,[M("&::before",`
 content: "";
 opacity: 0;
 position: absolute;
 left: 4px;
 top: 4px;
 height: calc(100% - 8px);
 width: calc(100% - 8px);
 border-radius: 50%;
 transform: scale(.8);
 background: var(--n-dot-color-active);
 transition: 
 opacity .3s var(--n-bezier),
 background-color .3s var(--n-bezier),
 transform .3s var(--n-bezier);
 `),D("checked",{boxShadow:"var(--n-box-shadow-active)"},[M("&::before",`
 opacity: 1;
 transform: scale(1);
 `)])]),R("label",`
 color: var(--n-text-color);
 padding: var(--n-label-padding);
 font-weight: var(--n-label-font-weight);
 display: inline-block;
 transition: color .3s var(--n-bezier);
 `),de("disabled",`
 cursor: pointer;
 `,[M("&:hover",[R("dot",{boxShadow:"var(--n-box-shadow-hover)"})]),D("focus",[M("&:not(:active)",[R("dot",{boxShadow:"var(--n-box-shadow-focus)"})])])]),D("disabled",`
 cursor: not-allowed;
 `,[R("dot",{boxShadow:"var(--n-box-shadow-disabled)",backgroundColor:"var(--n-color-disabled)"},[M("&::before",{backgroundColor:"var(--n-dot-color-disabled)"}),D("checked",`
 opacity: 1;
 `)]),R("label",{color:"var(--n-text-color-disabled)"}),N("radio-input",`
 cursor: not-allowed;
 `)])]);const Re={name:String,value:{type:[String,Number,Boolean],default:"on"},checked:{type:Boolean,default:void 0},defaultChecked:Boolean,disabled:{type:Boolean,default:void 0},label:String,size:String,onUpdateChecked:[Function,Array],"onUpdate:checked":[Function,Array],checkedValue:{type:Boolean,default:void 0}},ke=Ae("n-radio-group");function ze(t){const o=$e(ke,null),{mergedClsPrefixRef:n,mergedComponentPropsRef:i}=ce(t),d=xe(t,{mergedSize(l){const{size:c}=t;if(c!==void 0)return c;if(o){const{mergedSizeRef:{value:S}}=o;if(S!==void 0)return S}if(l)return l.mergedSize.value;const h=i?.value?.Radio?.size;return h||"medium"},mergedDisabled(l){return!!(t.disabled||o?.disabledRef.value||l?.disabled.value)}}),{mergedSizeRef:f,mergedDisabledRef:p}=d,m=b(null),v=b(null),g=b(t.defaultChecked),u=le(t,"checked"),y=_e(u,g),w=pe(()=>o?o.valueRef.value===t.value:y.value),_=pe(()=>{const{name:l}=t;if(l!==void 0)return l;if(o)return o.nameRef.value}),C=b(!1);function k(){if(o){const{doUpdateValue:l}=o,{value:c}=t;W(l,c)}else{const{onUpdateChecked:l,"onUpdate:checked":c}=t,{nTriggerFormInput:h,nTriggerFormChange:S}=d;l&&W(l,!0),c&&W(c,!0),h(),S(),g.value=!0}}function B(){p.value||w.value||k()}function I(){B(),m.value&&(m.value.checked=w.value)}function P(){C.value=!1}function V(){C.value=!0}return{mergedClsPrefix:o?o.mergedClsPrefixRef:n,inputRef:m,labelRef:v,mergedName:_,mergedDisabled:p,renderSafeChecked:w,focus:C,mergedSize:f,handleRadioInputChange:I,handleRadioInputBlur:P,handleRadioInputFocus:V}}const Ze=["value","name","checked","disabled","onChange","onFocus","onBlur"],Qe={...Q.props,...Re};var eo=Z({name:"Radio",props:Qe,setup(t){const o=ze(t),n=Q("Radio","-radio",Ye,ye,t,o.mergedClsPrefix),i=O(()=>{const{mergedSize:{value:g}}=o,{common:{cubicBezierEaseInOut:u},self:{boxShadow:y,boxShadowActive:w,boxShadowDisabled:_,boxShadowFocus:C,boxShadowHover:k,color:B,colorDisabled:I,colorActive:P,textColor:V,textColorDisabled:l,dotColorActive:c,dotColorDisabled:h,labelPadding:S,labelLineHeight:G,labelFontWeight:H,[Y("fontSize",g)]:L,[Y("radioSize",g)]:A}}=n.value;return{"--n-bezier":u,"--n-label-line-height":G,"--n-label-font-weight":H,"--n-box-shadow":y,"--n-box-shadow-active":w,"--n-box-shadow-disabled":_,"--n-box-shadow-focus":C,"--n-box-shadow-hover":k,"--n-color":B,"--n-color-active":P,"--n-color-disabled":I,"--n-dot-color-active":c,"--n-dot-color-disabled":h,"--n-font-size":L,"--n-radio-size":A,"--n-text-color":V,"--n-text-color-disabled":l,"--n-label-padding":S}}),{inlineThemeDisabled:d,mergedClsPrefixRef:f,mergedRtlRef:p}=ce(t),m=Ce("Radio",p,f),v=d?Se("radio",O(()=>o.mergedSize.value[0]),i,t):void 0;return Object.assign(o,{rtlEnabled:m,cssVars:d?void 0:i,themeClass:v?.themeClass,onRender:v?.onRender})},render(){const{$slots:t,mergedClsPrefix:o,onRender:n,label:i}=this;return n?.(),(()=>{const d=Le("f8c6901d8cd45c02");return z(),F("label",{class:E([`${o}-radio`,this.themeClass,this.rtlEnabled&&`${o}-radio--rtl`,this.mergedDisabled&&`${o}-radio--disabled`,this.renderSafeChecked&&`${o}-radio--checked`,this.focus&&`${o}-radio--focus`]),style:ue(this.cssVars)},[a("div",{class:E(`${o}-radio__dot-wrapper`)},[d[0]||(d[0]=K(" ",-1)),a("div",{class:E([`${o}-radio__dot`,this.renderSafeChecked&&`${o}-radio__dot--checked`])},null,2),a("input",{ref:"inputRef",type:"radio",class:E(`${o}-radio-input`),value:this.value,name:this.mergedName,checked:this.renderSafeChecked,disabled:this.mergedDisabled,onChange:this.handleRadioInputChange,onFocus:this.handleRadioInputFocus,onBlur:this.handleRadioInputBlur},null,42,Ze)],2),K(()=>we(t.default,f=>!f&&!i?null:(z(),F("div",{ref:"labelRef",class:E(`${o}-radio__label`)},[K(()=>f||i)],2))))],6)})()}});const oo=["value","name","checked","disabled","onChange","onFocus","onBlur"];var me=Z({name:"RadioButton",props:Re,setup:ze,render(){const{mergedClsPrefix:t}=this;return z(),F("label",{class:E([`${t}-radio-button`,this.mergedDisabled&&`${t}-radio-button--disabled`,this.renderSafeChecked&&`${t}-radio-button--checked`,this.focus&&[`${t}-radio-button--focus`]])},[a("input",{ref:"inputRef",type:"radio",class:E(`${t}-radio-input`),value:this.value,name:this.mergedName,checked:this.renderSafeChecked,disabled:this.mergedDisabled,onChange:this.handleRadioInputChange,onFocus:this.handleRadioInputFocus,onBlur:this.handleRadioInputBlur},null,42,oo),a("div",{class:E(`${t}-radio-button__state-border`)},null,2),K(()=>we(this.$slots.default,o=>!o&&!this.label?null:(z(),F("div",{ref:"labelRef",class:E(`${t}-radio__label`)},[K(()=>o||this.label)],2))))],2)}});function to(t,o="default",n=[]){const i=t.$slots[o];return i===void 0?n:i()}var no=N("radio-group",`
 display: inline-block;
 font-size: var(--n-font-size);
`,[R("splitor",`
 display: inline-block;
 vertical-align: bottom;
 width: 1px;
 transition:
 background-color .3s var(--n-bezier),
 opacity .3s var(--n-bezier);
 background: var(--n-button-border-color);
 `,[D("checked",{backgroundColor:"var(--n-button-border-color-active)"}),D("disabled",{opacity:"var(--n-opacity-disabled)"})]),D("button-group",`
 white-space: nowrap;
 height: var(--n-height);
 line-height: var(--n-height);
 `,[N("radio-button",{height:"var(--n-height)",lineHeight:"var(--n-height)"}),R("splitor",{height:"var(--n-height)"})]),N("radio-button",`
 vertical-align: bottom;
 outline: none;
 position: relative;
 user-select: none;
 -webkit-user-select: none;
 display: inline-block;
 box-sizing: border-box;
 padding-left: 14px;
 padding-right: 14px;
 white-space: nowrap;
 transition:
 background-color .3s var(--n-bezier),
 opacity .3s var(--n-bezier),
 border-color .3s var(--n-bezier),
 color .3s var(--n-bezier);
 background: var(--n-button-color);
 color: var(--n-button-text-color);
 border-top: 1px solid var(--n-button-border-color);
 border-bottom: 1px solid var(--n-button-border-color);
 `,[N("radio-input",`
 pointer-events: none;
 position: absolute;
 border: 0;
 border-radius: inherit;
 left: 0;
 right: 0;
 top: 0;
 bottom: 0;
 opacity: 0;
 z-index: 1;
 `),R("state-border",`
 z-index: 1;
 pointer-events: none;
 position: absolute;
 box-shadow: var(--n-button-box-shadow);
 transition: box-shadow .3s var(--n-bezier);
 left: -1px;
 bottom: -1px;
 right: -1px;
 top: -1px;
 `),M("&:first-child",`
 border-top-left-radius: var(--n-button-border-radius);
 border-bottom-left-radius: var(--n-button-border-radius);
 border-left: 1px solid var(--n-button-border-color);
 `,[R("state-border",`
 border-top-left-radius: var(--n-button-border-radius);
 border-bottom-left-radius: var(--n-button-border-radius);
 `)]),M("&:last-child",`
 border-top-right-radius: var(--n-button-border-radius);
 border-bottom-right-radius: var(--n-button-border-radius);
 border-right: 1px solid var(--n-button-border-color);
 `,[R("state-border",`
 border-top-right-radius: var(--n-button-border-radius);
 border-bottom-right-radius: var(--n-button-border-radius);
 `)]),de("disabled",`
 cursor: pointer;
 `,[M("&:hover",[R("state-border",`
 transition: box-shadow .3s var(--n-bezier);
 box-shadow: var(--n-button-box-shadow-hover);
 `),de("checked",{color:"var(--n-button-text-color-hover)"})]),D("focus",[M("&:not(:active)",[R("state-border",{boxShadow:"var(--n-button-box-shadow-focus)"})])])]),D("checked",`
 background: var(--n-button-color-active);
 color: var(--n-button-text-color-active);
 border-color: var(--n-button-border-color-active);
 `),D("disabled",`
 cursor: not-allowed;
 opacity: var(--n-opacity-disabled);
 `)])]);const ro=["onFocusin","onFocusout"];function ao(t,o,n){const i=[];let d=!1;for(let f=0;f<t.length;++f){const p=t[f],m=p.type?.name;m==="RadioButton"&&(d=!0);const v=p.props;if(m!=="RadioButton"){i.push(p);continue}if(f===0)i.push(p);else{const g=i[i.length-1].props,u=o===g.value,y=g.disabled,w=o===v.value,_=v.disabled,C=(u?2:0)+(y?0:1),k=(w?2:0)+(_?0:1),B={[`${n}-radio-group__splitor--disabled`]:y,[`${n}-radio-group__splitor--checked`]:u},I={[`${n}-radio-group__splitor--disabled`]:_,[`${n}-radio-group__splitor--checked`]:w},P=C<k?I:B;i.push((z(),F("div",{key:1,class:E([`${n}-radio-group__splitor`,P])},null,2)),p)}}return{children:i,isButtonGroup:d}}const so={...Q.props,name:String,options:Array,labelField:{type:String,default:"label"},valueField:{type:String,default:"value"},value:[String,Number,Boolean],defaultValue:{type:[String,Number,Boolean],default:null},size:String,disabled:{type:Boolean,default:void 0},"onUpdate:value":[Function,Array],onUpdateValue:[Function,Array]};var io=Z({name:"RadioGroup",props:so,setup(t){const o=b(null),{mergedSizeRef:n,mergedDisabledRef:i,nTriggerFormChange:d,nTriggerFormInput:f,nTriggerFormBlur:p,nTriggerFormFocus:m}=xe(t),{mergedClsPrefixRef:v,inlineThemeDisabled:g,mergedRtlRef:u}=ce(t),y=Q("Radio","-radio-group",no,ye,t,v),w=b(t.defaultValue),_=le(t,"value"),C=_e(_,w);function k(c){const{onUpdateValue:h,"onUpdate:value":S}=t;h&&W(h,c),S&&W(S,c),w.value=c,d(),f()}function B(c){const{value:h}=o;h&&(h.contains(c.relatedTarget)||m())}function I(c){const{value:h}=o;h&&(h.contains(c.relatedTarget)||p())}U(ke,{mergedClsPrefixRef:v,nameRef:le(t,"name"),valueRef:C,disabledRef:i,mergedSizeRef:n,doUpdateValue:k});const P=Ce("Radio",u,v),V=O(()=>{const{value:c}=n,{common:{cubicBezierEaseInOut:h},self:{buttonBorderColor:S,buttonBorderColorActive:G,buttonBorderRadius:H,buttonBoxShadow:L,buttonBoxShadowFocus:A,buttonBoxShadowHover:q,buttonColor:J,buttonColorActive:ee,buttonTextColor:X,buttonTextColorActive:oe,buttonTextColorHover:te,opacityDisabled:r,[Y("buttonHeight",c)]:e,[Y("fontSize",c)]:s}}=y.value;return{"--n-font-size":s,"--n-bezier":h,"--n-button-border-color":S,"--n-button-border-color-active":G,"--n-button-border-radius":H,"--n-button-box-shadow":L,"--n-button-box-shadow-focus":A,"--n-button-box-shadow-hover":q,"--n-button-color":J,"--n-button-color-active":ee,"--n-button-text-color":X,"--n-button-text-color-hover":te,"--n-button-text-color-active":oe,"--n-height":e,"--n-opacity-disabled":r}}),l=g?Se("radio-group",O(()=>n.value[0]),V,t):void 0;return{selfElRef:o,rtlEnabled:P,mergedClsPrefix:v,mergedValue:C,handleFocusout:I,handleFocusin:B,cssVars:g?void 0:V,themeClass:l?.themeClass,onRender:l?.onRender}},render(){const{mergedValue:t,mergedClsPrefix:o,handleFocusin:n,handleFocusout:i}=this,{options:d,labelField:f,valueField:p}=this.$props,{children:m,isButtonGroup:v}=ao(d?d.map(g=>{const u=g[p];return z(),ge(eo,{key:typeof u=="boolean"?`__n_${u}`:u,value:u,disabled:g.disabled,label:g[f]},null,8,["value","disabled","label"])}):Ne(to(this)),t,o);return this.onRender?.(),z(),F("div",{onFocusin:n,onFocusout:i,ref:"selfElRef",class:E([`${o}-radio-group`,this.rtlEnabled&&`${o}-radio-group--rtl`,this.themeClass,v&&`${o}-radio-group--button-group`]),style:ue(this.cssVars)},[K(()=>m)],46,ro)}});const lo={key:0,class:"screen-reconnect-pill"},uo={key:1,class:"pairing-stage"},co={class:"pair-card"},bo={class:"code-boxes"},vo={class:"pair-foot"},fo={class:"pin-card"},po={key:0,class:"pin-err"},ho={class:"pin-actions"},mo={class:"pin-card"},go={class:"setting-row"},xo={class:"setting-row"},wo={class:"setting-row"},Co={class:"setting-row"},So=1920,_o=1080,yo=Z({__name:"ScreenLayout",setup(t){const o=Ee(),n=Ke(),i=qe(),d=b(localStorage.getItem("xcpc_screen_fit")==="cover"?"cover":"contain"),f=b(1),p=b(!1),m=b(localStorage.getItem("xcpc_screen_particles")!=="0"),v=b(localStorage.getItem("xcpc_screen_pin")||"8888"),g=O(()=>o.query.preview!=="1"&&(o.query.pair==="1"||!!localStorage.getItem("xcpc_screen_id"))),u=b("checking"),y=b(""),w=b(o.query.scene||""),_=b(localStorage.getItem("xcpc_screen_name")||"主会场大屏"),C=b(!1),k=b(""),B=b(""),I=b(!1);U("screenParticlesEnabled",m),U("screenScale",f),U("screenPairedScene",w),U("screenPairedName",_);const P=b({}),V=b(""),l=b(null);U("screenEffects",P),U("screenCeremonyRev",V),U("screenMessage",l);const c=b(null);U("screenControl",c);const h=new Set;let S=null;function G(r,e){if(!r){e&&(l.value=null);return}if(e){l.value=r;return}h.has(r.id)||(h.add(r.id),l.value=r,S&&clearTimeout(S),S=setTimeout(()=>{l.value=null},15e3))}let H=null,L=null;function A(){const r=window.innerWidth/So,e=window.innerHeight/_o;f.value=d.value==="cover"?Math.max(r,e):Math.min(r,e)}function q(){p.value=!1,H&&clearTimeout(H),H=setTimeout(()=>{p.value=!0},3e3)}function J(r){r.ctrlKey&&r.altKey&&(r.key==="s"||r.key==="S")&&(r.preventDefault(),k.value="",B.value="",C.value=!0)}async function ee(){if(await n.refreshContests(),await n.syncServerClock(),i.connect(),o.query.contest_id&&typeof o.query.contest_id=="string"&&n.setCurrentContest(o.query.contest_id),!g.value){u.value="ready";return}try{const r=await ie.post("/api/v1/screens/register",{id:localStorage.getItem("xcpc_screen_id")||void 0,screen_type:o.path.includes("command")?"command":"venue",resolution:`${window.screen.width*(window.devicePixelRatio||1)}×${window.screen.height*(window.devicePixelRatio||1)}`},{headers:re()});localStorage.setItem("xcpc_screen_id",r.id),r.screen_token&&ae(r.screen_token),y.value=r.pair_code,u.value="pairing";const e=async()=>{try{const s=await ie.get(`/api/v1/screens/poll/${encodeURIComponent(r.id)}`,{headers:re()});if(s.paired){s.contest_id&&s.contest_id!==n.currentContestId&&n.setCurrentContest(s.contest_id),c.value=s.control||null;const x=s.control?.showing?.scene;x?w.value=x:s.current_scene&&(w.value=s.current_scene),s.name&&s.name!==_.value&&(_.value=s.name,localStorage.setItem("xcpc_screen_name",s.name)),s.effects&&(P.value=s.effects),s.ceremony_rev!==void 0&&(V.value=s.ceremony_rev),s.message?G(s.message,!0):s.broadcast&&s.control?.group?.events?.broadcast!==!1?G({id:s.broadcast.id,title:s.broadcast.title,content:s.broadcast.content},!1):l.value&&!h.has(l.value.id)&&(l.value=null),u.value="ready"}else u.value==="ready"&&(u.value="pairing",y.value=s.pair_code||y.value)}catch(s){s?.status===404?window.location.reload():s?.status===401&&(localStorage.removeItem("xcpc_screen_id"),ae(""),window.location.reload())}};L=setInterval(e,2e3),e()}catch{u.value="ready"}}function X(){k.value===v.value?(C.value=!1,I.value=!0):B.value="口令不正确，请重试"}function oe(){localStorage.setItem("xcpc_screen_particles",m.value?"1":"0"),localStorage.setItem("xcpc_screen_fit",d.value),A(),v.value.trim()&&localStorage.setItem("xcpc_screen_pin",v.value.trim()),I.value=!1}async function te(){const r=localStorage.getItem("xcpc_screen_id");if(r)try{await ie.post(`/api/v1/screens/${encodeURIComponent(r)}/self-unpair`,{},{headers:re()})}catch{}localStorage.removeItem("xcpc_screen_id"),localStorage.removeItem("xcpc_screen_name"),ae(""),I.value=!1,window.location.search="?pair=1"}return Be(()=>{A(),window.addEventListener("resize",A),window.addEventListener("mousemove",q),window.addEventListener("keydown",J),q(),ee(),i.on("screen",r=>{const e=r?.screen_id,s=localStorage.getItem("xcpc_screen_id")||"";e&&e!=="all"&&e!==s||(r?.scene&&(w.value=r.scene),r?.contest_id&&n.setCurrentContest(r.contest_id),r?.ceremony_rev&&(V.value=r.ceremony_rev),r?.effects&&Object.keys(r.effects).length&&(P.value=r.effects))})}),Fe(()=>{window.removeEventListener("resize",A),window.removeEventListener("mousemove",q),window.removeEventListener("keydown",J),H&&clearTimeout(H),L&&clearInterval(L),S&&clearTimeout(S)}),(r,e)=>{const s=He("RouterView");return z(),F("div",{class:De(["xh-screen-viewport",{"hide-cursor":p.value}])},[a("div",{class:"xh-screen-stage",style:ue({transform:`translate(-50%, -50%) scale(${f.value})`})},[!$(i).connected&&$(i).everConnected?(z(),F("div",lo,[...e[8]||(e[8]=[a("span",{class:"dot"},null,-1),a("span",null,"重连中",-1)])])):be("",!0),u.value==="pairing"?(z(),F("div",uo,[a("div",co,[e[10]||(e[10]=a("img",{src:Ue,alt:"XCPC Hub",class:"pair-logo"},null,-1)),e[11]||(e[11]=a("h1",null,"大屏配对",-1)),e[12]||(e[12]=a("p",null,"请在控制台「滚榜与颁奖」中输入下方 6 位配对码。",-1)),a("div",bo,[(z(!0),F(Pe,null,Te((y.value||"------").split(""),(x,Ie)=>(z(),F("span",{key:Ie,class:"digit"},ve(x),1))),128))]),a("div",vo,[T($(je),{size:15}),e[9]||(e[9]=a("span",null,"按 Ctrl + Alt + S 打开本机设置",-1))])])])):(z(),ge(s,{key:2}))],4),T($(he),{show:C.value,"onUpdate:show":e[2]||(e[2]=x=>C.value=x)},{default:j(()=>[a("div",fo,[a("h3",null,[T($(We),{size:18}),e[13]||(e[13]=ne(" 管理口令",-1))]),e[14]||(e[14]=a("p",null,"输入口令后可修改本机设置。",-1)),T($(se),{value:k.value,"onUpdate:value":e[0]||(e[0]=x=>k.value=x),type:"password","aria-label":"管理口令",onKeydown:Ve(X,["enter"])},null,8,["value"]),B.value?(z(),F("div",po,ve(B.value),1)):be("",!0),a("div",ho,[a("button",{type:"button",class:"xh-btn",onClick:e[1]||(e[1]=x=>C.value=!1)},"取消"),a("button",{type:"button",class:"xh-btn xh-btn-primary",onClick:X},"验证口令")])])]),_:1},8,["show"]),T($(he),{show:I.value,"onUpdate:show":e[7]||(e[7]=x=>I.value=x)},{default:j(()=>[a("div",mo,[e[21]||(e[21]=a("h3",null,"大屏设置",-1)),a("div",go,[e[15]||(e[15]=a("span",null,"背景与一血动效",-1)),T($(Ge),{value:m.value,"onUpdate:value":e[3]||(e[3]=x=>m.value=x)},null,8,["value"])]),a("div",xo,[e[18]||(e[18]=a("span",null,"画面适配",-1)),T($(io),{value:d.value,"onUpdate:value":e[4]||(e[4]=x=>d.value=x),size:"small"},{default:j(()=>[T($(me),{value:"contain"},{default:j(()=>[...e[16]||(e[16]=[ne("完整显示",-1)])]),_:1}),T($(me),{value:"cover"},{default:j(()=>[...e[17]||(e[17]=[ne("铺满裁切",-1)])]),_:1})]),_:1},8,["value"])]),a("div",wo,[e[19]||(e[19]=a("span",null,"大屏名称",-1)),T($(se),{class:"w-[200px]!",value:_.value,"onUpdate:value":e[5]||(e[5]=x=>_.value=x)},null,8,["value"])]),a("div",Co,[e[20]||(e[20]=a("span",null,"管理口令",-1)),T($(se),{class:"w-[200px]!",value:v.value,"onUpdate:value":e[6]||(e[6]=x=>v.value=x),type:"password"},null,8,["value"])]),a("div",{class:"pin-actions"},[a("button",{type:"button",class:"xh-btn xh-btn-danger",onClick:te},"解除配对"),a("button",{type:"button",class:"xh-btn xh-btn-primary",onClick:oe},"保存设置")])])]),_:1},8,["show"])],2)}}}),Lo=Oe(yo,[["__scopeId","data-v-c0364f71"]]);export{Lo as default};
