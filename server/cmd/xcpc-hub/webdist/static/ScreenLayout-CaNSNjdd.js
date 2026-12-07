import{i as He,r as c,H as ve,G as se,p as w,v as S,x as a,R as fe,k as M,u as Ce,W as D,K as Ve,J as Ue,_ as B,a4 as de,a5 as ce,L as O,F as Me,a6 as Le,B as E,z as Q,y as Ne,$ as Ge,ae as qe,a0 as Ke}from"./vendor-vue-BrVSPh_X.js";import{_ as me}from"./xcpc-logo-CjdzxG7d.js";import{s as ne,a as ue}from"./screenAuth-C_gFDsL7.js";import{I as ge}from"./Input-DsWodb5D.js";import{d as je,a7 as xe,p as j,Z as H,q as R,s as U,ae as be,f as pe,$ as ye,aa as _e,v as ee,i as We,e as ie,a2 as Oe,j as X,m as V,l as Re,an as ke,o as ze,a6 as ae,al as Xe,u as Je,M as we,a as re}from"./index-DlVrHAzE.js";import{u as Ie}from"./use-merged-state-BJuPg9ML.js";import{S as Ye}from"./Switch-Chbd965i.js";import{u as Ze}from"./contest-DLNur1uR.js";import{u as Qe}from"./realtime--B9ec29j.js";import{S as eo}from"./shield-alert-DwQGKDxr.js";import{M as oo}from"./monitor-Db21QnCQ.js";import{S as to}from"./settings-CkaF9Q-C.js";import{_ as no}from"./_plugin-vue_export-helper-DlAUqK2U.js";import"./Suffix-DwLl8Wl6.js";import"./enums-BDB4X6dq.js";import"./notify-MGu7qgNK.js";import"./createLucideIcon-ktP9BgNB.js";var ro={radioSizeSmall:"14px",radioSizeMedium:"16px",radioSizeLarge:"18px",labelPadding:"0 8px",labelFontWeight:"400"};function ao(n){const{borderColor:o,primaryColor:s,baseColor:i,textColorDisabled:u,inputColorDisabled:v,textColor2:p,opacityDisabled:_,borderRadius:h,fontSizeSmall:m,fontSizeMedium:b,fontSizeLarge:k,heightSmall:C,heightMedium:F,heightLarge:g,lineHeight:z}=n;return{...ro,labelLineHeight:z,buttonHeightSmall:C,buttonHeightMedium:F,buttonHeightLarge:g,fontSizeSmall:m,fontSizeMedium:b,fontSizeLarge:k,boxShadow:`inset 0 0 0 1px ${o}`,boxShadowActive:`inset 0 0 0 1px ${s}`,boxShadowFocus:`inset 0 0 0 1px ${s}, 0 0 0 2px ${xe(s,{alpha:.2})}`,boxShadowHover:`inset 0 0 0 1px ${s}`,boxShadowDisabled:`inset 0 0 0 1px ${o}`,color:i,colorDisabled:v,colorActive:"#0000",textColor:p,textColorDisabled:u,dotColorActive:s,dotColorDisabled:o,buttonBorderColor:o,buttonBorderColorActive:s,buttonBorderColorHover:o,buttonColor:i,buttonColorActive:i,buttonTextColor:p,buttonTextColorActive:s,buttonTextColorHover:s,opacityDisabled:_,buttonBoxShadowFocus:`inset 0 0 0 1px ${s}, 0 0 0 2px ${xe(s,{alpha:.3})}`,buttonBoxShadowHover:"inset 0 0 0 1px #0000",buttonBoxShadow:"inset 0 0 0 1px #0000",buttonBorderRadius:h}}const $e={common:je,self:ao};var so=j("radio",`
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
`,[H("checked",[R("dot",`
 background-color: var(--n-color-active);
 `)]),R("dot-wrapper",`
 position: relative;
 flex-shrink: 0;
 flex-grow: 0;
 width: var(--n-radio-size);
 `),j("radio-input",`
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
 `,[U("&::before",`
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
 `),H("checked",{boxShadow:"var(--n-box-shadow-active)"},[U("&::before",`
 opacity: 1;
 transform: scale(1);
 `)])]),R("label",`
 color: var(--n-text-color);
 padding: var(--n-label-padding);
 font-weight: var(--n-label-font-weight);
 display: inline-block;
 transition: color .3s var(--n-bezier);
 `),be("disabled",`
 cursor: pointer;
 `,[U("&:hover",[R("dot",{boxShadow:"var(--n-box-shadow-hover)"})]),H("focus",[U("&:not(:active)",[R("dot",{boxShadow:"var(--n-box-shadow-focus)"})])])]),H("disabled",`
 cursor: not-allowed;
 `,[R("dot",{boxShadow:"var(--n-box-shadow-disabled)",backgroundColor:"var(--n-color-disabled)"},[U("&::before",{backgroundColor:"var(--n-dot-color-disabled)"}),H("checked",`
 opacity: 1;
 `)]),R("label",{color:"var(--n-text-color-disabled)"}),j("radio-input",`
 cursor: not-allowed;
 `)])]);const Be={name:String,value:{type:[String,Number,Boolean],default:"on"},checked:{type:Boolean,default:void 0},defaultChecked:Boolean,disabled:{type:Boolean,default:void 0},label:String,size:String,onUpdateChecked:[Function,Array],"onUpdate:checked":[Function,Array],checkedValue:{type:Boolean,default:void 0}},Fe=We("n-radio-group");function Te(n){const o=He(Fe,null),{mergedClsPrefixRef:s,mergedComponentPropsRef:i}=pe(n),u=ye(n,{mergedSize(d){const{size:l}=n;if(l!==void 0)return l;if(o){const{mergedSizeRef:{value:y}}=o;if(y!==void 0)return y}if(d)return d.mergedSize.value;const x=i?.value?.Radio?.size;return x||"medium"},mergedDisabled(d){return!!(n.disabled||o?.disabledRef.value||d?.disabled.value)}}),{mergedSizeRef:v,mergedDisabledRef:p}=u,_=c(null),h=c(null),m=c(n.defaultChecked),b=ve(n,"checked"),k=Ie(b,m),C=_e(()=>o?o.valueRef.value===n.value:k.value),F=_e(()=>{const{name:d}=n;if(d!==void 0)return d;if(o)return o.nameRef.value}),g=c(!1);function z(){if(o){const{doUpdateValue:d}=o,{value:l}=n;ee(d,l)}else{const{onUpdateChecked:d,"onUpdate:checked":l}=n,{nTriggerFormInput:x,nTriggerFormChange:y}=u;d&&ee(d,!0),l&&ee(l,!0),x(),y(),m.value=!0}}function T(){p.value||C.value||z()}function $(){T(),_.value&&(_.value.checked=C.value)}function I(){g.value=!1}function A(){g.value=!0}return{mergedClsPrefix:o?o.mergedClsPrefixRef:s,inputRef:_,labelRef:h,mergedName:F,mergedDisabled:p,renderSafeChecked:C,focus:g,mergedSize:v,handleRadioInputChange:$,handleRadioInputBlur:I,handleRadioInputFocus:A}}const io=["value","name","checked","disabled","onChange","onFocus","onBlur"],lo={...ie.props,...Be};var co=se({name:"Radio",props:lo,setup(n){const o=Te(n),s=ie("Radio","-radio",so,$e,n,o.mergedClsPrefix),i=M(()=>{const{mergedSize:{value:m}}=o,{common:{cubicBezierEaseInOut:b},self:{boxShadow:k,boxShadowActive:C,boxShadowDisabled:F,boxShadowFocus:g,boxShadowHover:z,color:T,colorDisabled:$,colorActive:I,textColor:A,textColorDisabled:d,dotColorActive:l,dotColorDisabled:x,labelPadding:y,labelLineHeight:P,labelFontWeight:L,[ae("fontSize",m)]:N,[ae("radioSize",m)]:G}}=s.value;return{"--n-bezier":b,"--n-label-line-height":P,"--n-label-font-weight":L,"--n-box-shadow":k,"--n-box-shadow-active":C,"--n-box-shadow-disabled":F,"--n-box-shadow-focus":g,"--n-box-shadow-hover":z,"--n-color":T,"--n-color-active":I,"--n-color-disabled":$,"--n-dot-color-active":l,"--n-dot-color-disabled":x,"--n-font-size":N,"--n-radio-size":G,"--n-text-color":A,"--n-text-color-disabled":d,"--n-label-padding":y}}),{inlineThemeDisabled:u,mergedClsPrefixRef:v,mergedRtlRef:p}=pe(n),_=ke("Radio",p,v),h=u?ze("radio",M(()=>o.mergedSize.value[0]),i,n):void 0;return Object.assign(o,{rtlEnabled:_,cssVars:u?void 0:i,themeClass:h?.themeClass,onRender:h?.onRender})},render(){const{$slots:n,mergedClsPrefix:o,onRender:s,label:i}=this;return s?.(),(()=>{const u=Oe("f8c6901d8cd45c02");return w(),S("label",{class:V([`${o}-radio`,this.themeClass,this.rtlEnabled&&`${o}-radio--rtl`,this.mergedDisabled&&`${o}-radio--disabled`,this.renderSafeChecked&&`${o}-radio--checked`,this.focus&&`${o}-radio--focus`]),style:fe(this.cssVars)},[a("div",{class:V(`${o}-radio__dot-wrapper`)},[u[0]||(u[0]=X(" ",-1)),a("div",{class:V([`${o}-radio__dot`,this.renderSafeChecked&&`${o}-radio__dot--checked`])},null,2),a("input",{ref:"inputRef",type:"radio",class:V(`${o}-radio-input`),value:this.value,name:this.mergedName,checked:this.renderSafeChecked,disabled:this.mergedDisabled,onChange:this.handleRadioInputChange,onFocus:this.handleRadioInputFocus,onBlur:this.handleRadioInputBlur},null,42,io)],2),X(()=>Re(n.default,v=>!v&&!i?null:(w(),S("div",{ref:"labelRef",class:V(`${o}-radio__label`)},[X(()=>v||i)],2))))],6)})()}});const uo=["value","name","checked","disabled","onChange","onFocus","onBlur"];var Se=se({name:"RadioButton",props:Be,setup:Te,render(){const{mergedClsPrefix:n}=this;return w(),S("label",{class:V([`${n}-radio-button`,this.mergedDisabled&&`${n}-radio-button--disabled`,this.renderSafeChecked&&`${n}-radio-button--checked`,this.focus&&[`${n}-radio-button--focus`]])},[a("input",{ref:"inputRef",type:"radio",class:V(`${n}-radio-input`),value:this.value,name:this.mergedName,checked:this.renderSafeChecked,disabled:this.mergedDisabled,onChange:this.handleRadioInputChange,onFocus:this.handleRadioInputFocus,onBlur:this.handleRadioInputBlur},null,42,uo),a("div",{class:V(`${n}-radio-button__state-border`)},null,2),X(()=>Re(this.$slots.default,o=>!o&&!this.label?null:(w(),S("div",{ref:"labelRef",class:V(`${n}-radio__label`)},[X(()=>o||this.label)],2))))],2)}});function vo(n,o="default",s=[]){const i=n.$slots[o];return i===void 0?s:i()}var bo=j("radio-group",`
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
 `,[H("checked",{backgroundColor:"var(--n-button-border-color-active)"}),H("disabled",{opacity:"var(--n-opacity-disabled)"})]),H("button-group",`
 white-space: nowrap;
 height: var(--n-height);
 line-height: var(--n-height);
 `,[j("radio-button",{height:"var(--n-height)",lineHeight:"var(--n-height)"}),R("splitor",{height:"var(--n-height)"})]),j("radio-button",`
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
 `,[j("radio-input",`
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
 `),U("&:first-child",`
 border-top-left-radius: var(--n-button-border-radius);
 border-bottom-left-radius: var(--n-button-border-radius);
 border-left: 1px solid var(--n-button-border-color);
 `,[R("state-border",`
 border-top-left-radius: var(--n-button-border-radius);
 border-bottom-left-radius: var(--n-button-border-radius);
 `)]),U("&:last-child",`
 border-top-right-radius: var(--n-button-border-radius);
 border-bottom-right-radius: var(--n-button-border-radius);
 border-right: 1px solid var(--n-button-border-color);
 `,[R("state-border",`
 border-top-right-radius: var(--n-button-border-radius);
 border-bottom-right-radius: var(--n-button-border-radius);
 `)]),be("disabled",`
 cursor: pointer;
 `,[U("&:hover",[R("state-border",`
 transition: box-shadow .3s var(--n-bezier);
 box-shadow: var(--n-button-box-shadow-hover);
 `),be("checked",{color:"var(--n-button-text-color-hover)"})]),H("focus",[U("&:not(:active)",[R("state-border",{boxShadow:"var(--n-button-box-shadow-focus)"})])])]),H("checked",`
 background: var(--n-button-color-active);
 color: var(--n-button-text-color-active);
 border-color: var(--n-button-border-color-active);
 `),H("disabled",`
 cursor: not-allowed;
 opacity: var(--n-opacity-disabled);
 `)])]);const fo=["onFocusin","onFocusout"];function po(n,o,s){const i=[];let u=!1;for(let v=0;v<n.length;++v){const p=n[v],_=p.type?.name;_==="RadioButton"&&(u=!0);const h=p.props;if(_!=="RadioButton"){i.push(p);continue}if(v===0)i.push(p);else{const m=i[i.length-1].props,b=o===m.value,k=m.disabled,C=o===h.value,F=h.disabled,g=(b?2:0)+(k?0:1),z=(C?2:0)+(F?0:1),T={[`${s}-radio-group__splitor--disabled`]:k,[`${s}-radio-group__splitor--checked`]:b},$={[`${s}-radio-group__splitor--disabled`]:F,[`${s}-radio-group__splitor--checked`]:C},I=g<z?$:T;i.push((w(),S("div",{key:1,class:V([`${s}-radio-group__splitor`,I])},null,2)),p)}}return{children:i,isButtonGroup:u}}const ho={...ie.props,name:String,options:Array,labelField:{type:String,default:"label"},valueField:{type:String,default:"value"},value:[String,Number,Boolean],defaultValue:{type:[String,Number,Boolean],default:null},size:String,disabled:{type:Boolean,default:void 0},"onUpdate:value":[Function,Array],onUpdateValue:[Function,Array]};var mo=se({name:"RadioGroup",props:ho,setup(n){const o=c(null),{mergedSizeRef:s,mergedDisabledRef:i,nTriggerFormChange:u,nTriggerFormInput:v,nTriggerFormBlur:p,nTriggerFormFocus:_}=ye(n),{mergedClsPrefixRef:h,inlineThemeDisabled:m,mergedRtlRef:b}=pe(n),k=ie("Radio","-radio-group",bo,$e,n,h),C=c(n.defaultValue),F=ve(n,"value"),g=Ie(F,C);function z(l){const{onUpdateValue:x,"onUpdate:value":y}=n;x&&ee(x,l),y&&ee(y,l),C.value=l,u(),v()}function T(l){const{value:x}=o;x&&(x.contains(l.relatedTarget)||_())}function $(l){const{value:x}=o;x&&(x.contains(l.relatedTarget)||p())}D(Fe,{mergedClsPrefixRef:h,nameRef:ve(n,"name"),valueRef:g,disabledRef:i,mergedSizeRef:s,doUpdateValue:z});const I=ke("Radio",b,h),A=M(()=>{const{value:l}=s,{common:{cubicBezierEaseInOut:x},self:{buttonBorderColor:y,buttonBorderColorActive:P,buttonBorderRadius:L,buttonBoxShadow:N,buttonBoxShadowFocus:G,buttonBoxShadowHover:J,buttonColor:q,buttonColorActive:oe,buttonTextColor:K,buttonTextColorActive:Y,buttonTextColorHover:W,opacityDisabled:Z,[ae("buttonHeight",l)]:te,[ae("fontSize",l)]:le}}=k.value;return{"--n-font-size":le,"--n-bezier":x,"--n-button-border-color":y,"--n-button-border-color-active":P,"--n-button-border-radius":L,"--n-button-box-shadow":N,"--n-button-box-shadow-focus":G,"--n-button-box-shadow-hover":J,"--n-button-color":q,"--n-button-color-active":oe,"--n-button-text-color":K,"--n-button-text-color-hover":W,"--n-button-text-color-active":Y,"--n-height":te,"--n-opacity-disabled":Z}}),d=m?ze("radio-group",M(()=>s.value[0]),A,n):void 0;return{selfElRef:o,rtlEnabled:I,mergedClsPrefix:h,mergedValue:g,handleFocusout:$,handleFocusin:T,cssVars:m?void 0:A,themeClass:d?.themeClass,onRender:d?.onRender}},render(){const{mergedValue:n,mergedClsPrefix:o,handleFocusin:s,handleFocusout:i}=this,{options:u,labelField:v,valueField:p}=this.$props,{children:_,isButtonGroup:h}=po(u?u.map(m=>{const b=m[p];return w(),Ce(co,{key:typeof b=="boolean"?`__n_${b}`:b,value:b,disabled:m.disabled,label:m[v]},null,8,["value","disabled","label"])}):Xe(vo(this)),n,o);return this.onRender?.(),w(),S("div",{onFocusin:s,onFocusout:i,ref:"selfElRef",class:V([`${o}-radio-group`,this.rtlEnabled&&`${o}-radio-group--rtl`,this.themeClass,h&&`${o}-radio-group--button-group`]),style:fe(this.cssVars)},[X(()=>_)],46,fo)}});const go={key:0,class:"screen-reconnect-pill"},xo={key:1,class:"pairing-stage"},_o={key:2,class:"pairing-stage"},wo={class:"pair-card"},So={key:0},Co={key:1},yo={class:"code-boxes"},Ro={key:2,class:"mb-6"},ko=["href"],zo={class:"pair-foot"},Io={class:"pin-card"},$o={key:0,class:"pin-err"},Bo={class:"pin-actions"},Fo={class:"pin-card"},To={class:"setting-row"},Po={class:"setting-row"},Ao={class:"setting-row"},Eo=1920,Do=1080,Ho="39954c469b436350618625989b413572394346c4498a93f94a55f23210be40d9",Vo=se({__name:"ScreenLayout",setup(n){const o=Ge(),s=Ze(),i=Qe(),u=Je(),v=c(localStorage.getItem("xcpc_screen_fit")==="cover"?"cover":"contain"),p=c(1),_=c(!1),h=c(localStorage.getItem("xcpc_screen_particles")!=="0"),m=c(localStorage.getItem("xcpc_maint_pin_sha256")||Ho),b=M(()=>o.path.includes("/command")),k=M(()=>u.isAuthenticated&&u.hasPerm(["overview.view","proctor.wall","screen.control"])),C=M(()=>`/login?redirect=${encodeURIComponent(o.fullPath)}`),F=M(()=>b.value?!(k.value&&o.query.pair!=="1"&&!localStorage.getItem("xcpc_screen_id")||k.value&&o.query.preview==="1"):o.query.preview!=="1"&&(o.query.pair==="1"||!!localStorage.getItem("xcpc_screen_id"))),g=c("checking"),z=c(""),T=c(o.query.scene||""),$=c(localStorage.getItem("xcpc_screen_name")||"主会场大屏"),I=c(!1),A=c(""),d=c(""),l=c(!1);D("screenParticlesEnabled",h),D("screenScale",p),D("screenPairedScene",T),D("screenPairedName",$);const x=c({}),y=c(""),P=c(null);D("screenEffects",x),D("screenCeremonyRev",y),D("screenMessage",P);const L=c(null),N=c("classic"),G=c(null);D("screenControl",L),D("screenThemeStyle",N),D("screenReplay",G);const J=new Set;let q=null;function oe(t,e){if(!t){e&&(P.value=null);return}if(e){P.value=t;return}J.has(t.id)||(J.add(t.id),P.value=t,q&&clearTimeout(q),q=setTimeout(()=>{P.value=null},15e3))}let K=null,Y=null;function W(){const t=window.innerWidth/Eo,e=window.innerHeight/Do;p.value=v.value==="cover"?Math.max(t,e):Math.min(t,e)}function Z(){_.value=!1,K&&clearTimeout(K),K=setTimeout(()=>{_.value=!0},3e3)}function te(t){t.ctrlKey&&t.altKey&&(t.key==="s"||t.key==="S")&&(t.preventDefault(),A.value="",d.value="",I.value=!0)}async function le(){if(await u.ensureLoaded(),await s.refreshContests(),await s.syncServerClock(),i.connect(),o.query.contest_id&&typeof o.query.contest_id=="string"&&s.setCurrentContest(o.query.contest_id),!F.value){g.value="ready";return}try{const t=await re.post("/api/v1/screens/register",{id:localStorage.getItem("xcpc_screen_id")||void 0,screen_type:b.value?"command":"venue",resolution:`${window.screen.width*(window.devicePixelRatio||1)}×${window.screen.height*(window.devicePixelRatio||1)}`},{headers:ne()});localStorage.setItem("xcpc_screen_id",t.id),t.screen_token&&ue(t.screen_token),z.value=t.pair_code,g.value="pairing";const e=async()=>{try{const r=await re.get(`/api/v1/screens/poll/${encodeURIComponent(t.id)}`,{headers:ne()});if(r.control?.maintenance_pin_sha256&&(m.value=r.control.maintenance_pin_sha256,localStorage.setItem("xcpc_maint_pin_sha256",r.control.maintenance_pin_sha256)),r.paired){r.contest_id&&r.contest_id!==s.currentContestId&&s.setCurrentContest(r.contest_id),L.value=r.control||null,r.control?.group?.theme_style&&(N.value=r.control.group.theme_style==="icpc_live"?"icpc_live":"classic"),r.control?.replay?.replay_id&&(G.value=r.control.replay);const f=r.control?.showing?.scene;f?T.value=f:r.current_scene&&(T.value=r.current_scene),r.name&&r.name!==$.value&&($.value=r.name,localStorage.setItem("xcpc_screen_name",r.name)),r.effects&&(x.value=r.effects),r.ceremony_rev!==void 0&&(y.value=r.ceremony_rev),r.message?oe(r.message,!0):r.broadcast&&r.control?.group?.events?.broadcast!==!1?oe({id:r.broadcast.id,title:r.broadcast.title,content:r.broadcast.content},!1):P.value&&!J.has(P.value.id)&&(P.value=null),g.value="ready"}else g.value==="ready"&&(g.value="pairing",z.value=r.pair_code||z.value)}catch(r){r?.status===404?window.location.reload():r?.status===401&&(localStorage.removeItem("xcpc_screen_id"),ue(""),window.location.reload())}};Y=setInterval(e,2e3),e()}catch{g.value=b.value&&!k.value?"pairing":"ready"}}async function Pe(t){if(typeof crypto<"u"&&crypto.subtle){const e=await crypto.subtle.digest("SHA-256",new TextEncoder().encode(t));return Array.from(new Uint8Array(e)).map(r=>r.toString(16).padStart(2,"0")).join("")}return""}async function he(){const t=A.value.trim();if(!t){d.value="请输入全局维护口令";return}try{const e=await re.post("/api/v1/proctor/verify-super-pass",{password:t,contest_id:s.currentContestId||"",screen_id:localStorage.getItem("xcpc_screen_id")||"screen_local"},{headers:ne()});if(e.pin_sha256&&(m.value=e.pin_sha256,localStorage.setItem("xcpc_maint_pin_sha256",e.pin_sha256)),e.verified||e.valid){I.value=!1,l.value=!0;return}d.value="维护口令不正确，请与控制台「系统状态」或「客户端分发」核对";return}catch(e){if(e?.status===401){d.value="维护口令不正确，请与控制台「系统状态」或「客户端分发」核对";return}const r=await Pe(`xcpc-maint-v1:${t}`);if(r&&r===m.value){I.value=!1,l.value=!0;return}d.value="离线口令校验未通过，请重试"}}function Ae(){localStorage.setItem("xcpc_screen_particles",h.value?"1":"0"),localStorage.setItem("xcpc_screen_fit",v.value),W(),l.value=!1}async function Ee(){const t=localStorage.getItem("xcpc_screen_id");if(t)try{await re.post(`/api/v1/screens/${encodeURIComponent(t)}/self-unpair`,{},{headers:ne()})}catch{}localStorage.removeItem("xcpc_screen_id"),localStorage.removeItem("xcpc_screen_name"),ue(""),l.value=!1,window.location.search="?pair=1"}return Ve(()=>{W(),window.addEventListener("resize",W),window.addEventListener("mousemove",Z),window.addEventListener("keydown",te),Z(),le(),i.on("screen",t=>{const e=t?.screen_id,r=localStorage.getItem("xcpc_screen_id")||"";if(e&&e!=="all"&&e!==r)return;const f=L.value?.group?.id||"";t?.group_id&&f&&t.group_id!==f||Array.isArray(t?.group_ids)&&t.group_ids.length&&f&&!t.group_ids.includes(f)||(t?.scene&&(T.value=t.scene),t?.contest_id&&s.setCurrentContest(t.contest_id),t?.ceremony_rev&&(y.value=t.ceremony_rev),t?.effects&&Object.keys(t.effects).length&&(x.value=t.effects),t?.theme_style&&(N.value=t.theme_style==="icpc_live"?"icpc_live":"classic"),t?.replay?.replay_id&&(G.value=t.replay))})}),Ue(()=>{window.removeEventListener("resize",W),window.removeEventListener("mousemove",Z),window.removeEventListener("keydown",te),K&&clearTimeout(K),Y&&clearInterval(Y),q&&clearTimeout(q)}),(t,e)=>{const r=Ke("RouterView");return w(),S("div",{class:Ne(["xh-screen-viewport",{"hide-cursor":_.value}])},[a("div",{class:"xh-screen-stage",style:fe({transform:`translate(-50%, -50%) scale(${p.value})`})},[!B(i).connected&&B(i).everConnected?(w(),S("div",go,[...e[7]||(e[7]=[a("span",{class:"dot"},null,-1),a("span",null,"重连中",-1)])])):de("",!0),g.value==="checking"?(w(),S("div",xo,[...e[8]||(e[8]=[a("div",{class:"pair-card"},[a("img",{src:me,alt:"XCPC Hub",class:"pair-logo"}),a("p",{class:"m-0!"},"正在验证大屏授权状态…")],-1)])])):g.value==="pairing"?(w(),S("div",_o,[a("div",wo,[e[12]||(e[12]=a("img",{src:me,alt:"XCPC Hub",class:"pair-logo"},null,-1)),a("h1",null,ce(b.value?"指挥大屏安全门禁":"大屏配对"),1),b.value?(w(),S("p",So,[...e[9]||(e[9]=[O(" 指挥大屏包含敏感监考、设备与机位态势，已开启加密门禁保护。",-1),a("br",null,null,-1),O(" 请在控制台「大屏播控」中输入下方 6 位配对码授权投屏，或登录工作人员账号。 ",-1)])])):(w(),S("p",Co,"请在控制台「大屏播控」或「滚榜与颁奖」中输入下方 6 位配对码。")),a("div",yo,[(w(!0),S(Me,null,Le((z.value||"------").split(""),(f,De)=>(w(),S("span",{key:De,class:"digit"},ce(f),1))),128))]),b.value?(w(),S("div",Ro,[a("a",{href:C.value,class:"pair-login-btn"},[E(B(eo),{size:16}),e[10]||(e[10]=O("工作人员账号登录",-1))],8,ko)])):de("",!0),a("div",zo,[E(B(oo),{size:15}),e[11]||(e[11]=a("span",null,"按 Ctrl + Alt + S 打开本机设置",-1))])])])):(w(),Ce(r,{key:3}))],4),E(B(we),{show:I.value,"onUpdate:show":e[2]||(e[2]=f=>I.value=f)},{default:Q(()=>[a("div",Io,[a("h3",null,[E(B(to),{size:18}),e[13]||(e[13]=O(" 管理口令",-1))]),e[14]||(e[14]=a("p",null,"输入口令后可修改本机设置。",-1)),E(B(ge),{value:A.value,"onUpdate:value":e[0]||(e[0]=f=>A.value=f),type:"password","aria-label":"管理口令",onKeydown:qe(he,["enter"])},null,8,["value"]),d.value?(w(),S("div",$o,ce(d.value),1)):de("",!0),a("div",Bo,[a("button",{type:"button",class:"xh-btn",onClick:e[1]||(e[1]=f=>I.value=!1)},"取消"),a("button",{type:"button",class:"xh-btn xh-btn-primary",onClick:he},"验证口令")])])]),_:1},8,["show"]),E(B(we),{show:l.value,"onUpdate:show":e[6]||(e[6]=f=>l.value=f)},{default:Q(()=>[a("div",Fo,[e[20]||(e[20]=a("h3",null,"大屏设置",-1)),a("div",To,[e[15]||(e[15]=a("span",null,"背景与一血动效",-1)),E(B(Ye),{value:h.value,"onUpdate:value":e[3]||(e[3]=f=>h.value=f)},null,8,["value"])]),a("div",Po,[e[18]||(e[18]=a("span",null,"画面适配",-1)),E(B(mo),{value:v.value,"onUpdate:value":e[4]||(e[4]=f=>v.value=f),size:"small"},{default:Q(()=>[E(B(Se),{value:"contain"},{default:Q(()=>[...e[16]||(e[16]=[O("完整显示",-1)])]),_:1}),E(B(Se),{value:"cover"},{default:Q(()=>[...e[17]||(e[17]=[O("铺满裁切",-1)])]),_:1})]),_:1},8,["value"])]),a("div",Ao,[e[19]||(e[19]=a("span",null,"大屏名称",-1)),E(B(ge),{class:"w-[200px]!",value:$.value,"onUpdate:value":e[5]||(e[5]=f=>$.value=f)},null,8,["value"])]),e[21]||(e[21]=a("div",{class:"setting-row"},[a("span",null,"全局维护口令"),a("span",{class:"text-xs text-ink-3"},"由控制台「系统设置」统一管控并自动同步")],-1)),a("div",{class:"pin-actions"},[a("button",{type:"button",class:"xh-btn xh-btn-danger",onClick:Ee},"解除配对"),a("button",{type:"button",class:"xh-btn xh-btn-primary",onClick:Ae},"保存设置")])])]),_:1},8,["show"])],2)}}}),tt=no(Vo,[["__scopeId","data-v-90997554"]]);export{tt as default};
