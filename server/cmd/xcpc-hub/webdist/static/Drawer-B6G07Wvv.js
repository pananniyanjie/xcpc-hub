import{c as ye,aC as ze,d as xe,m as P,j as q,aE as Se,x as K,aJ as $e,aI as V,f as J,an as Ce,aK as Be,a5 as ke,ad as Ee,a9 as Re,ac as He,s as n,aL as D,p as u,Z as v,q as x,aM as Fe,e as Z,aN as Me,a1 as Te,aO as Ie,o as We,aP as Pe,v as S,aQ as De}from"./index-DlVrHAzE.js";import{f as _}from"./Popover-B7U2IWG1.js";import{G,Y as U,Z as j,p as f,v as M,u as C,S as Q,O as Oe,R as ee,U as N,r as $,i as Ae,E as Le,w as Ue,J as Ne,k as w,W,H as Y}from"./vendor-vue-BrVSPh_X.js";import{u as X}from"./use-merged-state-BJuPg9ML.js";function _e(e){const{modalColor:o,textColor1:t,textColor2:g,boxShadow3:h,lineHeight:p,fontWeightStrong:c,dividerColor:m,closeColorHover:b,closeColorPressed:y,closeIconColor:B,closeIconColorHover:k,closeIconColorPressed:E,borderRadius:z,primaryColorHover:R}=e;return{bodyPadding:"16px 24px",borderRadius:z,headerPadding:"16px 24px",footerPadding:"16px 24px",color:o,textColor:g,titleTextColor:t,titleFontSize:"18px",titleFontWeight:c,boxShadow:h,lineHeight:p,headerBorderBottom:`1px solid ${m}`,footerBorderTop:`1px solid ${m}`,closeIconColor:B,closeIconColorHover:k,closeIconColorPressed:E,closeSize:"22px",closeIconSize:"18px",closeColorHover:b,closeColorPressed:y,closeBorderRadius:z,resizableTriggerColorHover:R}}const je=ye({name:"Drawer",common:xe,peers:{Scrollbar:ze},self:_e}),Ye=["onMouseenter","onMouseleave","onMousedown"],Xe={key:1,role:"none"};var qe=G({name:"NDrawerContent",inheritAttrs:!1,props:{blockScroll:Boolean,show:{type:Boolean,default:void 0},displayDirective:{type:String,required:!0},placement:{type:String,required:!0},contentClass:String,contentStyle:[Object,String],nativeScrollbar:{type:Boolean,required:!0},scrollbarProps:Object,trapFocus:{type:Boolean,default:!0},autoFocus:{type:Boolean,default:!0},showMask:{type:[Boolean,String],required:!0},maxWidth:Number,maxHeight:Number,minWidth:Number,minHeight:Number,resizable:Boolean,onClickoutside:Function,onAfterLeave:Function,onAfterEnter:Function,onEsc:Function},setup(e){const o=$(!!e.show),t=$(null),g=Ae(V);let h=0,p="",c=null;const m=$(!1),b=$(!1),y=w(()=>e.placement==="top"||e.placement==="bottom"),{mergedClsPrefixRef:B,mergedRtlRef:k}=J(e),E=Ce("Drawer",k,B),z=r,R=i=>{b.value=!0,h=y.value?i.clientY:i.clientX,p=document.body.style.cursor,document.body.style.cursor=y.value?"ns-resize":"ew-resize",document.body.addEventListener("mousemove",F),document.body.addEventListener("mouseleave",z),document.body.addEventListener("mouseup",r)},T=()=>{c!==null&&(window.clearTimeout(c),c=null),b.value?m.value=!0:c=window.setTimeout(()=>{m.value=!0},300)},O=()=>{c!==null&&(window.clearTimeout(c),c=null),m.value=!1},{doUpdateHeight:A,doUpdateWidth:L}=g,H=i=>{const{maxWidth:s}=e;if(s&&i>s)return s;const{minWidth:l}=e;return l&&i<l?l:i},I=i=>{const{maxHeight:s}=e;if(s&&i>s)return s;const{minHeight:l}=e;return l&&i<l?l:i};function F(i){if(b.value)if(y.value){let s=t.value?.offsetHeight||0;const l=h-i.clientY;s+=e.placement==="bottom"?l:-l,s=I(s),A(s),h=i.clientY}else{let s=t.value?.offsetWidth||0;const l=h-i.clientX;s+=e.placement==="right"?l:-l,s=H(s),L(s),h=i.clientX}}function r(){b.value&&(h=0,b.value=!1,document.body.style.cursor=p,document.body.removeEventListener("mousemove",F),document.body.removeEventListener("mouseup",r),document.body.removeEventListener("mouseleave",z))}Le(()=>{e.show&&(o.value=!0)}),Ue(()=>e.show,i=>{i||r()}),Ne(()=>{r()});const a=w(()=>{const{show:i}=e,s=[[j,i]];return e.showMask||s.push([ke,e.onClickoutside,void 0,{capture:!0}]),s});function d(){o.value=!1,e.onAfterLeave?.()}return Be(w(()=>e.blockScroll&&o.value)),W(Ee,t),W(Re,null),W(He,null),{bodyRef:t,rtlEnabled:E,mergedClsPrefix:g.mergedClsPrefixRef,isMounted:g.isMountedRef,mergedTheme:g.mergedThemeRef,displayed:o,transitionName:w(()=>({right:"slide-in-from-right-transition",left:"slide-in-from-left-transition",top:"slide-in-from-top-transition",bottom:"slide-in-from-bottom-transition"})[e.placement]),handleAfterLeave:d,bodyDirectives:a,handleMousedownResizeTrigger:R,handleMouseenterResizeTrigger:T,handleMouseleaveResizeTrigger:O,isDragging:b,isHoverOnResizeTrigger:m}},render(){const{$slots:e,mergedClsPrefix:o}=this;return this.displayDirective==="show"||this.displayed||this.show?U((f(),M("div",Xe,[(f(),C($e,{disabled:!this.showMask||!this.trapFocus,active:this.show,autoFocus:this.autoFocus,onEsc:this.onEsc},{default:()=>(f(),C(Q,{name:this.transitionName,appear:this.isMounted,onAfterEnter:this.onAfterEnter,onAfterLeave:this.handleAfterLeave},{default:()=>U(Oe("div",N(this.$attrs,{role:"dialog",ref:"bodyRef","aria-modal":"true",class:[`${o}-drawer`,this.rtlEnabled&&`${o}-drawer--rtl`,`${o}-drawer--${this.placement}-placement`,this.isDragging&&`${o}-drawer--unselectable`,this.nativeScrollbar&&`${o}-drawer--native-scrollbar`]}),[this.resizable?(f(),M("div",{key:2,class:P([`${o}-drawer__resize-trigger`,(this.isDragging||this.isHoverOnResizeTrigger)&&`${o}-drawer__resize-trigger--hover`]),onMouseenter:this.handleMouseenterResizeTrigger,onMouseleave:this.handleMouseleaveResizeTrigger,onMousedown:this.handleMousedownResizeTrigger},null,42,Ye)):null,this.nativeScrollbar?(f(),M("div",{key:3,class:P([`${o}-drawer-content-wrapper`,this.contentClass]),style:ee(this.contentStyle),role:"none"},[q(()=>e.default?.())],6)):(f(),C(Se,N({key:4},this.scrollbarProps,{contentStyle:this.contentStyle,contentClass:[`${o}-drawer-content-wrapper`,this.contentClass],theme:this.mergedTheme.peers.Scrollbar,themeOverrides:this.mergedTheme.peerOverrides.Scrollbar}),K(e),1040,["contentStyle","contentClass","theme","themeOverrides"]))]),this.bodyDirectives)},1032,["name","appear","onAfterEnter","onAfterLeave"]))},1032,["disabled","active","autoFocus","onEsc"]))])),[[j,this.displayDirective==="if"||this.displayed||this.show]]):null}});const{cubicBezierEaseIn:Ke,cubicBezierEaseOut:Ve}=D;function Je({duration:e="0.3s",leaveDuration:o="0.2s",name:t="slide-in-from-bottom"}={}){return[n(`&.${t}-transition-leave-active`,{transition:`transform ${o} ${Ke}`}),n(`&.${t}-transition-enter-active`,{transition:`transform ${e} ${Ve}`}),n(`&.${t}-transition-enter-to`,{transform:"translateY(0)"}),n(`&.${t}-transition-enter-from`,{transform:"translateY(100%)"}),n(`&.${t}-transition-leave-from`,{transform:"translateY(0)"}),n(`&.${t}-transition-leave-to`,{transform:"translateY(100%)"})]}const{cubicBezierEaseIn:Ze,cubicBezierEaseOut:Ge}=D;function Qe({duration:e="0.3s",leaveDuration:o="0.2s",name:t="slide-in-from-left"}={}){return[n(`&.${t}-transition-leave-active`,{transition:`transform ${o} ${Ze}`}),n(`&.${t}-transition-enter-active`,{transition:`transform ${e} ${Ge}`}),n(`&.${t}-transition-enter-to`,{transform:"translateX(0)"}),n(`&.${t}-transition-enter-from`,{transform:"translateX(-100%)"}),n(`&.${t}-transition-leave-from`,{transform:"translateX(0)"}),n(`&.${t}-transition-leave-to`,{transform:"translateX(-100%)"})]}const{cubicBezierEaseIn:et,cubicBezierEaseOut:tt}=D;function rt({duration:e="0.3s",leaveDuration:o="0.2s",name:t="slide-in-from-right"}={}){return[n(`&.${t}-transition-leave-active`,{transition:`transform ${o} ${et}`}),n(`&.${t}-transition-enter-active`,{transition:`transform ${e} ${tt}`}),n(`&.${t}-transition-enter-to`,{transform:"translateX(0)"}),n(`&.${t}-transition-enter-from`,{transform:"translateX(100%)"}),n(`&.${t}-transition-leave-from`,{transform:"translateX(0)"}),n(`&.${t}-transition-leave-to`,{transform:"translateX(100%)"})]}const{cubicBezierEaseIn:ot,cubicBezierEaseOut:nt}=D;function it({duration:e="0.3s",leaveDuration:o="0.2s",name:t="slide-in-from-top"}={}){return[n(`&.${t}-transition-leave-active`,{transition:`transform ${o} ${ot}`}),n(`&.${t}-transition-enter-active`,{transition:`transform ${e} ${nt}`}),n(`&.${t}-transition-enter-to`,{transform:"translateY(0)"}),n(`&.${t}-transition-enter-from`,{transform:"translateY(-100%)"}),n(`&.${t}-transition-leave-from`,{transform:"translateY(0)"}),n(`&.${t}-transition-leave-to`,{transform:"translateY(-100%)"})]}var st=n([u("drawer",`
 word-break: break-word;
 line-height: var(--n-line-height);
 position: absolute;
 pointer-events: all;
 box-shadow: var(--n-box-shadow);
 transition:
 background-color .3s var(--n-bezier),
 color .3s var(--n-bezier);
 background-color: var(--n-color);
 color: var(--n-text-color);
 box-sizing: border-box;
 `,[rt(),Qe(),it(),Je(),v("unselectable",`
 user-select: none; 
 -webkit-user-select: none;
 `),v("native-scrollbar",[u("drawer-content-wrapper",`
 overflow: auto;
 height: 100%;
 `)]),x("resize-trigger",`
 position: absolute;
 background-color: #0000;
 transition: background-color .3s var(--n-bezier);
 `,[v("hover",`
 background-color: var(--n-resize-trigger-color-hover);
 `)]),u("drawer-content-wrapper",`
 box-sizing: border-box;
 `),u("drawer-content",`
 height: 100%;
 display: flex;
 flex-direction: column;
 `,[v("native-scrollbar",[u("drawer-body-content-wrapper",`
 height: 100%;
 overflow: auto;
 `)]),u("drawer-body",`
 flex: 1 0 0;
 overflow: hidden;
 `),u("drawer-body-content-wrapper",`
 box-sizing: border-box;
 padding: var(--n-body-padding);
 `),u("drawer-header",`
 font-weight: var(--n-title-font-weight);
 line-height: 1;
 font-size: var(--n-title-font-size);
 color: var(--n-title-text-color);
 padding: var(--n-header-padding);
 transition: border .3s var(--n-bezier);
 border-bottom: 1px solid var(--n-divider-color);
 border-bottom: var(--n-header-border-bottom);
 display: flex;
 justify-content: space-between;
 align-items: center;
 `,[x("main",`
 flex: 1;
 `),x("close",`
 margin-left: 6px;
 transition:
 background-color .3s var(--n-bezier),
 color .3s var(--n-bezier);
 `)]),u("drawer-footer",`
 display: flex;
 justify-content: flex-end;
 border-top: var(--n-footer-border-top);
 transition: border .3s var(--n-bezier);
 padding: var(--n-footer-padding);
 `)]),v("right-placement",`
 top: 0;
 bottom: 0;
 right: 0;
 border-top-left-radius: var(--n-border-radius);
 border-bottom-left-radius: var(--n-border-radius);
 `,[x("resize-trigger",`
 width: 3px;
 height: 100%;
 top: 0;
 left: 0;
 transform: translateX(-1.5px);
 cursor: ew-resize;
 `)]),v("left-placement",`
 top: 0;
 bottom: 0;
 left: 0;
 border-top-right-radius: var(--n-border-radius);
 border-bottom-right-radius: var(--n-border-radius);
 `,[x("resize-trigger",`
 width: 3px;
 height: 100%;
 top: 0;
 right: 0;
 transform: translateX(1.5px);
 cursor: ew-resize;
 `)]),v("top-placement",`
 top: 0;
 left: 0;
 right: 0;
 border-bottom-left-radius: var(--n-border-radius);
 border-bottom-right-radius: var(--n-border-radius);
 `,[x("resize-trigger",`
 width: 100%;
 height: 3px;
 bottom: 0;
 left: 0;
 transform: translateY(1.5px);
 cursor: ns-resize;
 `)]),v("bottom-placement",`
 left: 0;
 bottom: 0;
 right: 0;
 border-top-left-radius: var(--n-border-radius);
 border-top-right-radius: var(--n-border-radius);
 `,[x("resize-trigger",`
 width: 100%;
 height: 3px;
 top: 0;
 left: 0;
 transform: translateY(-1.5px);
 cursor: ns-resize;
 `)])]),n("body",[n(">",[u("drawer-container",`
 position: fixed;
 `)])]),u("drawer-container",`
 position: relative;
 position: absolute;
 left: 0;
 right: 0;
 top: 0;
 bottom: 0;
 pointer-events: none;
 `,[n("> *",`
 pointer-events: all;
 `)]),u("drawer-mask",`
 background-color: rgba(0, 0, 0, .3);
 position: absolute;
 left: 0;
 right: 0;
 top: 0;
 bottom: 0;
 `,[v("invisible",`
 background-color: rgba(0, 0, 0, 0)
 `),Fe({enterDuration:"0.2s",leaveDuration:"0.2s",enterCubicBezier:"var(--n-bezier-in)",leaveCubicBezier:"var(--n-bezier-out)"})])]);const at=["onClick"],lt={...Z.props,show:Boolean,width:[Number,String],height:[Number,String],placement:{type:String,default:"right"},maskClosable:{type:Boolean,default:!0},showMask:{type:[Boolean,String],default:!0},to:[String,Object],displayDirective:{type:String,default:"if"},nativeScrollbar:{type:Boolean,default:!0},zIndex:Number,onMaskClick:Function,scrollbarProps:Object,contentClass:String,contentStyle:[Object,String],trapFocus:{type:Boolean,default:!0},onEsc:Function,autoFocus:{type:Boolean,default:!0},closeOnEsc:{type:Boolean,default:!0},blockScroll:{type:Boolean,default:!0},maxWidth:Number,maxHeight:Number,minWidth:Number,minHeight:Number,resizable:Boolean,defaultWidth:{type:[Number,String],default:251},defaultHeight:{type:[Number,String],default:251},onUpdateWidth:[Function,Array],onUpdateHeight:[Function,Array],"onUpdate:width":[Function,Array],"onUpdate:height":[Function,Array],"onUpdate:show":[Function,Array],onUpdateShow:[Function,Array],onAfterEnter:Function,onAfterLeave:Function,drawerStyle:[String,Object],drawerClass:String,target:null,onShow:Function,onHide:Function};var ft=G({name:"Drawer",inheritAttrs:!1,props:lt,setup(e){const{mergedClsPrefixRef:o,namespaceRef:t,inlineThemeDisabled:g}=J(e),h=Te(),p=Z("Drawer","-drawer",st,je,e,o),c=$(e.defaultWidth),m=$(e.defaultHeight),b=X(Y(e,"width"),c),y=X(Y(e,"height"),m),B=w(()=>{const{placement:r}=e;return r==="top"||r==="bottom"?"":_(b.value)}),k=w(()=>{const{placement:r}=e;return r==="left"||r==="right"?"":_(y.value)}),E=r=>{const{onUpdateWidth:a,"onUpdate:width":d}=e;a&&S(a,r),d&&S(d,r),c.value=r},z=r=>{const{onUpdateHeight:a,"onUpdate:width":d}=e;a&&S(a,r),d&&S(d,r),m.value=r},R=w(()=>[{width:B.value,height:k.value},e.drawerStyle||""]);function T(r){const{onMaskClick:a,maskClosable:d}=e;d&&H(!1),a&&a(r)}function O(r){T(r)}const A=Ie();function L(r){e.onEsc?.(),e.show&&e.closeOnEsc&&Pe(r)&&(A.value||H(!1))}function H(r){const{onHide:a,onUpdateShow:d,"onUpdate:show":i}=e;d&&S(d,r),i&&S(i,r),a&&!r&&S(a,r)}W(V,{isMountedRef:h,mergedThemeRef:p,mergedClsPrefixRef:o,doUpdateShow:H,doUpdateHeight:z,doUpdateWidth:E});const I=w(()=>{const{common:{cubicBezierEaseInOut:r,cubicBezierEaseIn:a,cubicBezierEaseOut:d},self:{color:i,textColor:s,boxShadow:l,lineHeight:te,headerPadding:re,footerPadding:oe,borderRadius:ne,bodyPadding:ie,titleFontSize:se,titleTextColor:ae,titleFontWeight:le,headerBorderBottom:de,footerBorderTop:ce,closeIconColor:ue,closeIconColorHover:he,closeIconColorPressed:fe,closeColorHover:me,closeColorPressed:be,closeIconSize:ge,closeSize:ve,closeBorderRadius:pe,resizableTriggerColorHover:we}}=p.value;return{"--n-line-height":te,"--n-color":i,"--n-border-radius":ne,"--n-text-color":s,"--n-box-shadow":l,"--n-bezier":r,"--n-bezier-out":d,"--n-bezier-in":a,"--n-header-padding":re,"--n-body-padding":ie,"--n-footer-padding":oe,"--n-title-text-color":ae,"--n-title-font-size":se,"--n-title-font-weight":le,"--n-header-border-bottom":de,"--n-footer-border-top":ce,"--n-close-icon-color":ue,"--n-close-icon-color-hover":he,"--n-close-icon-color-pressed":fe,"--n-close-size":ve,"--n-close-color-hover":me,"--n-close-color-pressed":be,"--n-close-icon-size":ge,"--n-close-border-radius":pe,"--n-resize-trigger-color-hover":we}}),F=g?We("drawer",void 0,I,e):void 0;return{mergedClsPrefix:o,namespace:t,mergedBodyStyle:R,handleOutsideClick:O,handleMaskClick:T,handleEsc:L,mergedTheme:p,cssVars:g?void 0:I,themeClass:F?.themeClass,onRender:F?.onRender,isMounted:h}},render(){const{mergedClsPrefix:e}=this;return f(),C(Me,{to:this.to,show:this.show},{default:()=>(this.onRender?.(),U((f(),M("div",{class:P([`${e}-drawer-container`,this.namespace,this.themeClass]),style:ee(this.cssVars),role:"none"},[this.showMask?(f(),C(Q,{key:0,name:"fade-in-transition",appear:this.isMounted},{default:()=>this.show?(f(),M("div",{key:1,"aria-hidden":!0,class:P([`${e}-drawer-mask`,this.showMask==="transparent"&&`${e}-drawer-mask--invisible`]),onClick:this.handleMaskClick},null,10,at)):null},1032,["appear"])):q(()=>null),(f(),C(qe,N(this.$attrs,{class:[this.drawerClass,this.$attrs.class],style:[this.mergedBodyStyle,this.$attrs.style],blockScroll:this.blockScroll,contentStyle:this.contentStyle,contentClass:this.contentClass,placement:this.placement,scrollbarProps:this.scrollbarProps,show:this.show,displayDirective:this.displayDirective,nativeScrollbar:this.nativeScrollbar,onAfterEnter:this.onAfterEnter,onAfterLeave:this.onAfterLeave,trapFocus:this.trapFocus,autoFocus:this.autoFocus,resizable:this.resizable,maxHeight:this.maxHeight,minHeight:this.minHeight,maxWidth:this.maxWidth,minWidth:this.minWidth,showMask:this.showMask,onEsc:this.handleEsc,onClickoutside:this.handleOutsideClick}),K(this.$slots),1040,["class","style","blockScroll","contentStyle","contentClass","placement","scrollbarProps","show","displayDirective","nativeScrollbar","onAfterEnter","onAfterLeave","trapFocus","autoFocus","resizable","maxHeight","minHeight","maxWidth","minWidth","showMask","onEsc","onClickoutside"]))],6)),[[De,{zIndex:this.zIndex,enabled:this.show}]]))},1032,["to","show"])}});export{ft as D};
