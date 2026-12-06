import{d as ve,a7 as ge,p as X,q as a,b2 as Y,s as U,Z as s,ae as q,e as J,bx as j,j as l,m as o,f as me,$ as pe,o as we,v as N,l as w,aW as xe,b3 as ye,a6 as x,aT as A,aS as d}from"./index-CCAUIsME.js";import{u as ke}from"./use-merged-state-BJuPg9ML.js";import{G as Se,p as b,v as y,x as k,R as G,r as O,k as H,u as Z,U as Ce,H as Be}from"./vendor-vue-BrVSPh_X.js";var Re={buttonHeightSmall:"14px",buttonHeightMedium:"18px",buttonHeightLarge:"22px",buttonWidthSmall:"14px",buttonWidthMedium:"18px",buttonWidthLarge:"22px",buttonWidthPressedSmall:"20px",buttonWidthPressedMedium:"24px",buttonWidthPressedLarge:"28px",railHeightSmall:"18px",railHeightMedium:"22px",railHeightLarge:"26px",railWidthSmall:"32px",railWidthMedium:"40px",railWidthLarge:"48px"};function _e(e){const{primaryColor:c,opacityDisabled:f,borderRadius:r,textColor3:S}=e;return{...Re,iconColor:S,textColor:"white",loadingColor:c,opacityDisabled:f,railColor:"rgba(0, 0, 0, .14)",railColorActive:c,buttonBoxShadow:"0 1px 4px 0 rgba(0, 0, 0, 0.3), inset 0 0 1px 0 rgba(0, 0, 0, 0.05)",buttonColor:"#FFF",railBorderRadiusSmall:r,railBorderRadiusMedium:r,railBorderRadiusLarge:r,buttonBorderRadiusSmall:r,buttonBorderRadiusMedium:r,buttonBorderRadiusLarge:r,boxShadowFocus:`0 0 0 2px ${ge(c,{alpha:.2})}`}}const $e={common:ve,self:_e};var ze=X("switch",`
 height: var(--n-height);
 min-width: var(--n-width);
 vertical-align: middle;
 user-select: none;
 -webkit-user-select: none;
 display: inline-flex;
 outline: none;
 justify-content: center;
 align-items: center;
`,[a("children-placeholder",`
 height: var(--n-rail-height);
 display: flex;
 flex-direction: column;
 overflow: hidden;
 pointer-events: none;
 visibility: hidden;
 `),a("rail-placeholder",`
 display: flex;
 flex-wrap: none;
 `),a("button-placeholder",`
 width: calc(1.75 * var(--n-rail-height));
 height: var(--n-rail-height);
 `),X("base-loading",`
 position: absolute;
 top: 50%;
 left: 50%;
 transform: translateX(-50%) translateY(-50%);
 font-size: calc(var(--n-button-width) - 4px);
 color: var(--n-loading-color);
 transition: color .3s var(--n-bezier);
 `,[Y({left:"50%",top:"50%",originalTransform:"translateX(-50%) translateY(-50%)"})]),a("checked, unchecked",`
 transition: color .3s var(--n-bezier);
 color: var(--n-text-color);
 box-sizing: border-box;
 position: absolute;
 white-space: nowrap;
 top: 0;
 bottom: 0;
 display: flex;
 align-items: center;
 line-height: 1;
 `),a("checked",`
 right: 0;
 padding-right: calc(1.25 * var(--n-rail-height) - var(--n-offset));
 `),a("unchecked",`
 left: 0;
 justify-content: flex-end;
 padding-left: calc(1.25 * var(--n-rail-height) - var(--n-offset));
 `),U("&:focus",[a("rail",`
 box-shadow: var(--n-box-shadow-focus);
 `)]),s("round",[a("rail","border-radius: calc(var(--n-rail-height) / 2);",[a("button","border-radius: calc(var(--n-button-height) / 2);")])]),q("disabled",[q("icon",[s("rubber-band",[s("pressed",[a("rail",[a("button","max-width: var(--n-button-width-pressed);")])]),a("rail",[U("&:active",[a("button","max-width: var(--n-button-width-pressed);")])]),s("active",[s("pressed",[a("rail",[a("button","left: calc(100% - var(--n-offset) - var(--n-button-width-pressed));")])]),a("rail",[U("&:active",[a("button","left: calc(100% - var(--n-offset) - var(--n-button-width-pressed));")])])])])])]),s("active",[a("rail",[a("button","left: calc(100% - var(--n-button-width) - var(--n-offset))")])]),a("rail",`
 overflow: hidden;
 height: var(--n-rail-height);
 min-width: var(--n-rail-width);
 border-radius: var(--n-rail-border-radius);
 cursor: pointer;
 position: relative;
 transition:
 opacity .3s var(--n-bezier),
 background .3s var(--n-bezier),
 box-shadow .3s var(--n-bezier);
 background-color: var(--n-rail-color);
 `,[a("button-icon",`
 color: var(--n-icon-color);
 transition: color .3s var(--n-bezier);
 font-size: calc(var(--n-button-height) - 4px);
 position: absolute;
 left: 0;
 right: 0;
 top: 0;
 bottom: 0;
 display: flex;
 justify-content: center;
 align-items: center;
 line-height: 1;
 `,[Y()]),a("button",`
 align-items: center; 
 top: var(--n-offset);
 left: var(--n-offset);
 height: var(--n-button-height);
 width: var(--n-button-width-pressed);
 max-width: var(--n-button-width);
 border-radius: var(--n-button-border-radius);
 background-color: var(--n-button-color);
 box-shadow: var(--n-button-box-shadow);
 box-sizing: border-box;
 cursor: inherit;
 content: "";
 position: absolute;
 transition:
 background-color .3s var(--n-bezier),
 left .3s var(--n-bezier),
 opacity .3s var(--n-bezier),
 max-width .3s var(--n-bezier),
 box-shadow .3s var(--n-bezier);
 `)]),s("active",[a("rail","background-color: var(--n-rail-color-active);")]),s("loading",[a("rail",`
 cursor: wait;
 `)]),s("disabled",[a("rail",`
 cursor: not-allowed;
 opacity: .5;
 `)])]);const Ve=["aria-checked","tabindex","onClick","onFocus","onBlur","onKeyup","onKeydown"],Fe={...J.props,size:String,value:{type:[String,Number,Boolean],default:void 0},loading:Boolean,defaultValue:{type:[String,Number,Boolean],default:!1},disabled:{type:Boolean,default:void 0},round:{type:Boolean,default:!0},"onUpdate:value":[Function,Array],onUpdateValue:[Function,Array],checkedValue:{type:[String,Number,Boolean],default:!0},uncheckedValue:{type:[String,Number,Boolean],default:!1},railStyle:Function,rubberBand:{type:Boolean,default:!0},spinProps:Object,onChange:[Function,Array]};let $;var Me=Se({name:"Switch",props:Fe,slots:Object,setup(e){$===void 0&&(typeof CSS<"u"?typeof CSS.supports<"u"?$=CSS.supports("width","max(1px)"):$=!1:$=!0);const{mergedClsPrefixRef:c,inlineThemeDisabled:f,mergedComponentPropsRef:r}=me(e),S=J("Switch","-switch",ze,$e,e,c),v=pe(e,{mergedSize(t){if(e.size!==void 0)return e.size;if(t)return t.mergedSize.value;const p=r?.value?.Switch?.size;return p||"medium"}}),{mergedSizeRef:C,mergedDisabledRef:g}=v,B=O(e.defaultValue),z=Be(e,"value"),m=ke(z,B),V=H(()=>m.value===e.checkedValue),i=O(!1),n=O(!1),R=H(()=>{const{railStyle:t}=e;if(t)return t({focused:n.value,checked:V.value})});function F(t){const{"onUpdate:value":p,onChange:W,onUpdateValue:P}=e,{nTriggerFormInput:M,nTriggerFormChange:T}=v;p&&N(p,t),P&&N(P,t),W&&N(W,t),B.value=t,M(),T()}function Q(){const{nTriggerFormFocus:t}=v;t()}function ee(){const{nTriggerFormBlur:t}=v;t()}function te(){e.loading||g.value||(m.value!==e.checkedValue?F(e.checkedValue):F(e.uncheckedValue))}function ae(){n.value=!0,Q()}function ie(){n.value=!1,ee(),i.value=!1}function oe(t){e.loading||g.value||t.key===" "&&(m.value!==e.checkedValue?F(e.checkedValue):F(e.uncheckedValue),i.value=!1)}function re(t){e.loading||g.value||t.key===" "&&(t.preventDefault(),i.value=!0)}const E=H(()=>{const{value:t}=C,{self:{opacityDisabled:p,railColor:W,railColorActive:P,buttonBoxShadow:M,buttonColor:T,boxShadowFocus:ne,loadingColor:le,textColor:se,iconColor:de,[x("buttonHeight",t)]:u,[x("buttonWidth",t)]:ce,[x("buttonWidthPressed",t)]:ue,[x("railHeight",t)]:h,[x("railWidth",t)]:_,[x("railBorderRadius",t)]:he,[x("buttonBorderRadius",t)]:be},common:{cubicBezierEaseInOut:fe}}=S.value;let K,L,D;return $?(K=`calc((${h} - ${u}) / 2)`,L=`max(${h}, ${u})`,D=`max(${_}, calc(${_} + ${u} - ${h}))`):(K=A((d(h)-d(u))/2),L=A(Math.max(d(h),d(u))),D=d(h)>d(u)?_:A(d(_)+d(u)-d(h))),{"--n-bezier":fe,"--n-button-border-radius":be,"--n-button-box-shadow":M,"--n-button-color":T,"--n-button-width":ce,"--n-button-width-pressed":ue,"--n-button-height":u,"--n-height":L,"--n-offset":K,"--n-opacity-disabled":p,"--n-rail-border-radius":he,"--n-rail-color":W,"--n-rail-color-active":P,"--n-rail-height":h,"--n-rail-width":_,"--n-width":D,"--n-box-shadow-focus":ne,"--n-loading-color":le,"--n-text-color":se,"--n-icon-color":de}}),I=f?we("switch",H(()=>C.value[0]),E,e):void 0;return{handleClick:te,handleBlur:ie,handleFocus:ae,handleKeyup:oe,handleKeydown:re,mergedRailStyle:R,pressed:i,mergedClsPrefix:c,mergedValue:m,checked:V,mergedDisabled:g,cssVars:f?void 0:E,themeClass:I?.themeClass,onRender:I?.onRender}},render(){const{mergedClsPrefix:e,mergedDisabled:c,checked:f,mergedRailStyle:r,onRender:S,$slots:v}=this;S?.();const{checked:C,unchecked:g,icon:B,"checked-icon":z,"unchecked-icon":m}=v,V=!(j(B)&&j(z)&&j(m));return b(),y("div",{role:"switch","aria-checked":f,class:o([`${e}-switch`,this.themeClass,V&&`${e}-switch--icon`,f&&`${e}-switch--active`,c&&`${e}-switch--disabled`,this.round&&`${e}-switch--round`,this.loading&&`${e}-switch--loading`,this.pressed&&`${e}-switch--pressed`,this.rubberBand&&`${e}-switch--rubber-band`]),tabindex:this.mergedDisabled?void 0:0,style:G(this.cssVars),onClick:this.handleClick,onFocus:this.handleFocus,onBlur:this.handleBlur,onKeyup:this.handleKeyup,onKeydown:this.handleKeydown},[k("div",{class:o(`${e}-switch__rail`),"aria-hidden":"true",style:G(r)},[l(()=>w(C,i=>w(g,n=>i||n?(b(),y("div",{key:4,"aria-hidden":!0,class:o(`${e}-switch__children-placeholder`)},[k("div",{class:o(`${e}-switch__rail-placeholder`)},[k("div",{class:o(`${e}-switch__button-placeholder`)},null,2),l(()=>i)],2),k("div",{class:o(`${e}-switch__rail-placeholder`)},[k("div",{class:o(`${e}-switch__button-placeholder`)},null,2),l(()=>n)],2)],2)):null))),k("div",{class:o(`${e}-switch__button`)},[l(()=>w(B,i=>w(z,n=>w(m,R=>(b(),Z(ye,null,{default:()=>this.loading?(b(),Z(xe,Ce({key:"loading",clsPrefix:e,strokeWidth:20},this.spinProps),null,16,["clsPrefix"])):this.checked&&(n||i)?(b(),y("div",{class:o(`${e}-switch__button-icon`),key:n?"checked-icon":"icon"},[l(()=>n||i)],2)):!this.checked&&(R||i)?(b(),y("div",{class:o(`${e}-switch__button-icon`),key:R?"unchecked-icon":"icon"},[l(()=>R||i)],2)):null},1024)))))),l(()=>w(C,i=>i&&(b(),y("div",{key:"checked",class:o(`${e}-switch__checked`)},[l(()=>i)],2)))),l(()=>w(g,i=>i&&(b(),y("div",{key:"unchecked",class:o(`${e}-switch__unchecked`)},[l(()=>i)],2))))],2)],6)],46,Ve)}});export{Me as S};
