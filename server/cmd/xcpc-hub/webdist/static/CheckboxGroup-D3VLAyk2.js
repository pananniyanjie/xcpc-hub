import{d as me,a7 as xe,a2 as V,s as x,p as c,Z as $,q as R,b2 as ge,bA as pe,bB as Ce,e as W,l as ye,j as _,m as S,Q as ze,f as O,aa as we,$ as q,an as Re,o as Se,bC as Te,v as t,b3 as De,a6 as j,i as $e}from"./index-DlVrHAzE.js";import{u as Q}from"./use-merged-state-BJuPg9ML.js";import{x as M,G as Y,p as T,v as F,B as _e,R as Fe,r as K,i as Me,k as I,H as N,F as G,u as Be,W as Ae}from"./vendor-vue-BrVSPh_X.js";var Pe={sizeSmall:"14px",sizeMedium:"16px",sizeLarge:"18px",labelPadding:"0 8px",labelFontWeight:"400"};function Ie(e){const{baseColor:l,inputColorDisabled:d,cardColor:s,modalColor:k,popoverColor:v,textColorDisabled:g,borderColor:i,primaryColor:r,textColor2:D,fontSizeSmall:m,fontSizeMedium:p,fontSizeLarge:a,borderRadiusSmall:f,lineHeight:n}=e;return{...Pe,labelLineHeight:n,fontSizeSmall:m,fontSizeMedium:p,fontSizeLarge:a,borderRadius:f,color:l,colorChecked:r,colorDisabled:d,colorDisabledChecked:d,colorTableHeader:s,colorTableHeaderModal:k,colorTableHeaderPopover:v,checkMarkColor:l,checkMarkColorDisabled:g,checkMarkColorDisabledChecked:g,border:`1px solid ${i}`,borderDisabled:`1px solid ${i}`,borderDisabledChecked:`1px solid ${i}`,borderChecked:`1px solid ${r}`,borderFocus:`1px solid ${r}`,boxShadowFocus:`0 0 0 2px ${xe(r,{alpha:.3})}`,textColor:D,textColorDisabled:g}}const He={common:me,self:Ie};var Ue=()=>(()=>{const e=V("75be776d8875fa17");return e[0]||(e[0]=M("svg",{viewBox:"0 0 64 64",class:"check-icon"},[M("path",{d:"M50.42,16.76L22.34,39.45l-8.1-11.46c-1.12-1.58-3.3-1.96-4.88-0.84c-1.58,1.12-1.95,3.3-0.84,4.88l10.26,14.51  c0.56,0.79,1.42,1.31,2.38,1.45c0.16,0.02,0.32,0.03,0.48,0.03c0.8,0,1.57-0.27,2.2-0.78l30.99-25.03c1.5-1.21,1.74-3.42,0.52-4.92  C54.13,15.78,51.93,15.55,50.42,16.76z"})],-1))})(),Ke=()=>(()=>{const e=V("c6eed899356c8404");return e[0]||(e[0]=M("svg",{viewBox:"0 0 100 100",class:"line-icon"},[M("path",{d:"M80.2,55.5H21.4c-2.8,0-5.1-2.5-5.1-5.5l0,0c0-3,2.3-5.5,5.1-5.5h58.7c2.8,0,5.1,2.5,5.1,5.5l0,0C85.2,53.1,82.9,55.5,80.2,55.5z"})],-1))})(),Ne=x([c("checkbox",`
 font-size: var(--n-font-size);
 outline: none;
 cursor: pointer;
 display: inline-flex;
 flex-wrap: nowrap;
 align-items: flex-start;
 word-break: break-word;
 line-height: var(--n-size);
 --n-merged-color-table: var(--n-color-table);
 `,[$("show-label","line-height: var(--n-label-line-height);"),x("&:hover",[c("checkbox-box",[R("border","border: var(--n-border-checked);")])]),x("&:focus:not(:active)",[c("checkbox-box",[R("border",`
 border: var(--n-border-focus);
 box-shadow: var(--n-box-shadow-focus);
 `)])]),$("inside-table",[c("checkbox-box",`
 background-color: var(--n-merged-color-table);
 `)]),$("checked",[c("checkbox-box",`
 background-color: var(--n-color-checked);
 `,[c("checkbox-icon",[x(".check-icon",`
 opacity: 1;
 transform: scale(1);
 `)])])]),$("indeterminate",[c("checkbox-box",[c("checkbox-icon",[x(".check-icon",`
 opacity: 0;
 transform: scale(.5);
 `),x(".line-icon",`
 opacity: 1;
 transform: scale(1);
 `)])])]),$("checked, indeterminate",[x("&:focus:not(:active)",[c("checkbox-box",[R("border",`
 border: var(--n-border-checked);
 box-shadow: var(--n-box-shadow-focus);
 `)])]),c("checkbox-box",`
 background-color: var(--n-color-checked);
 border-left: 0;
 border-top: 0;
 `,[R("border",{border:"var(--n-border-checked)"})])]),$("disabled",{cursor:"not-allowed"},[$("checked",[c("checkbox-box",`
 background-color: var(--n-color-disabled-checked);
 `,[R("border",{border:"var(--n-border-disabled-checked)"}),c("checkbox-icon",[x(".check-icon, .line-icon",{fill:"var(--n-check-mark-color-disabled-checked)"})])])]),c("checkbox-box",`
 background-color: var(--n-color-disabled);
 `,[R("border",`
 border: var(--n-border-disabled);
 `),c("checkbox-icon",[x(".check-icon, .line-icon",`
 fill: var(--n-check-mark-color-disabled);
 `)])]),R("label",`
 color: var(--n-text-color-disabled);
 `)]),c("checkbox-box-wrapper",`
 position: relative;
 width: var(--n-size);
 flex-shrink: 0;
 flex-grow: 0;
 user-select: none;
 -webkit-user-select: none;
 `),c("checkbox-box",`
 position: absolute;
 left: 0;
 top: 50%;
 transform: translateY(-50%);
 height: var(--n-size);
 width: var(--n-size);
 display: inline-block;
 box-sizing: border-box;
 border-radius: var(--n-border-radius);
 background-color: var(--n-color);
 transition: background-color 0.3s var(--n-bezier);
 `,[R("border",`
 transition:
 border-color .3s var(--n-bezier),
 box-shadow .3s var(--n-bezier);
 border-radius: inherit;
 position: absolute;
 left: 0;
 right: 0;
 top: 0;
 bottom: 0;
 border: var(--n-border);
 `),c("checkbox-icon",`
 display: flex;
 align-items: center;
 justify-content: center;
 position: absolute;
 left: 1px;
 right: 1px;
 top: 1px;
 bottom: 1px;
 `,[x(".check-icon, .line-icon",`
 width: 100%;
 fill: var(--n-check-mark-color);
 opacity: 0;
 transform: scale(0.5);
 transform-origin: center;
 transition:
 fill 0.3s var(--n-bezier),
 transform 0.3s var(--n-bezier),
 opacity 0.3s var(--n-bezier),
 border-color 0.3s var(--n-bezier);
 `),ge({left:"1px",top:"1px"})])]),R("label",`
 color: var(--n-text-color);
 transition: color .3s var(--n-bezier);
 user-select: none;
 -webkit-user-select: none;
 padding: var(--n-label-padding);
 font-weight: var(--n-label-font-weight);
 `,[x("&:empty",{display:"none"})])]),pe(c("checkbox",`
 --n-merged-color-table: var(--n-color-table-modal);
 `)),Ce(c("checkbox",`
 --n-merged-color-table: var(--n-color-table-popover);
 `))]);const Ve=["id"],Ee=["tabindex","aria-checked","aria-labelledby","onKeyup","onKeydown","onClick"],Le={...W.props,size:String,checked:{type:[Boolean,String,Number],default:void 0},defaultChecked:{type:[Boolean,String,Number],default:!1},value:[String,Number],disabled:{type:Boolean,default:void 0},indeterminate:Boolean,label:String,focusable:{type:Boolean,default:!0},checkedValue:{type:[Boolean,String,Number],default:!0},uncheckedValue:{type:[Boolean,String,Number],default:!1},"onUpdate:checked":[Function,Array],onUpdateChecked:[Function,Array],privateInsideTable:Boolean,onChange:[Function,Array]};var je=Y({name:"Checkbox",props:Le,setup(e){const l=Me(Z,null),d=K(null),{mergedClsPrefixRef:s,inlineThemeDisabled:k,mergedRtlRef:v,mergedComponentPropsRef:g}=O(e),i=K(e.defaultChecked),r=N(e,"checked"),D=Q(r,i),m=we(()=>{if(l){const o=l.valueSetRef.value;return o&&e.value!==void 0?o.has(e.value):!1}else return D.value===e.checkedValue}),p=q(e,{mergedSize(o){const{size:z}=e;if(z!==void 0)return z;if(l){const{value:h}=l.mergedSizeRef;if(h!==void 0)return h}if(o){const{mergedSize:h}=o;if(h!==void 0)return h.value}const w=g?.value?.Checkbox?.size;return w||"medium"},mergedDisabled(o){const{disabled:z}=e;if(z!==void 0)return z;if(l){if(l.disabledRef.value)return!0;const{maxRef:{value:w},checkedCountRef:h}=l;if(w!==void 0&&h.value>=w&&!m.value)return!0;const{minRef:{value:B}}=l;if(B!==void 0&&h.value<=B&&m.value)return!0}return o?o.disabled.value:!1}}),{mergedDisabledRef:a,mergedSizeRef:f}=p,n=W("Checkbox","-checkbox",Ne,He,e,s);function b(o){if(l&&e.value!==void 0)l.toggleCheckbox(!m.value,e.value);else{const{onChange:z,"onUpdate:checked":w,onUpdateChecked:h}=e,{nTriggerFormInput:B,nTriggerFormChange:U}=p,A=m.value?e.uncheckedValue:e.checkedValue;w&&t(w,A,o),h&&t(h,A,o),z&&t(z,A,o),B(),U(),i.value=A}}function C(o){a.value||b(o)}function y(o){if(!a.value)switch(o.key){case" ":case"Enter":b(o)}}function u(o){switch(o.key){case" ":o.preventDefault()}}const P={focus:()=>{d.value?.focus()},blur:()=>{d.value?.blur()}},H=Re("Checkbox",v,s),E=I(()=>{const{value:o}=f,{common:{cubicBezierEaseInOut:z},self:{borderRadius:w,color:h,colorChecked:B,colorDisabled:U,colorTableHeader:A,colorTableHeaderModal:J,colorTableHeaderPopover:X,checkMarkColor:ee,checkMarkColorDisabled:oe,border:re,borderFocus:ae,borderDisabled:le,borderChecked:ce,boxShadowFocus:ne,textColor:ie,textColorDisabled:te,checkMarkColorDisabledChecked:de,colorDisabledChecked:se,borderDisabledChecked:be,labelPadding:ue,labelLineHeight:he,labelFontWeight:fe,[j("fontSize",o)]:ke,[j("size",o)]:ve}}=n.value;return{"--n-label-line-height":he,"--n-label-font-weight":fe,"--n-size":ve,"--n-bezier":z,"--n-border-radius":w,"--n-border":re,"--n-border-checked":ce,"--n-border-focus":ae,"--n-border-disabled":le,"--n-border-disabled-checked":be,"--n-box-shadow-focus":ne,"--n-color":h,"--n-color-checked":B,"--n-color-table":A,"--n-color-table-modal":J,"--n-color-table-popover":X,"--n-color-disabled":U,"--n-color-disabled-checked":se,"--n-text-color":ie,"--n-text-color-disabled":te,"--n-check-mark-color":ee,"--n-check-mark-color-disabled":oe,"--n-check-mark-color-disabled-checked":de,"--n-font-size":ke,"--n-label-padding":ue}}),L=k?Se("checkbox",I(()=>f.value[0]),E,e):void 0;return Object.assign(p,P,{rtlEnabled:H,selfRef:d,mergedClsPrefix:s,mergedDisabled:a,renderedChecked:m,mergedTheme:n,labelId:Te(),handleClick:C,handleKeyUp:y,handleKeyDown:u,cssVars:k?void 0:E,themeClass:L?.themeClass,onRender:L?.onRender})},render(){const{$slots:e,renderedChecked:l,mergedDisabled:d,indeterminate:s,privateInsideTable:k,cssVars:v,labelId:g,label:i,mergedClsPrefix:r,focusable:D,handleKeyUp:m,handleKeyDown:p,handleClick:a}=this;this.onRender?.();const f=ye(e.default,n=>i||n?(T(),F("span",{key:1,class:S(`${r}-checkbox__label`),id:g},[_(()=>i||n)],10,Ve)):null);return(()=>{const n=V("70be6e74cd27cb50");return T(),F("div",{ref:"selfRef",class:S([`${r}-checkbox`,this.themeClass,this.rtlEnabled&&`${r}-checkbox--rtl`,l&&`${r}-checkbox--checked`,d&&`${r}-checkbox--disabled`,s&&`${r}-checkbox--indeterminate`,k&&`${r}-checkbox--inside-table`,f&&`${r}-checkbox--show-label`]),tabindex:d||!D?void 0:0,role:"checkbox","aria-checked":s?"mixed":l,"aria-labelledby":g,style:Fe(v),onKeyup:m,onKeydown:p,onClick:a,onMousedown:n[0]||(n[0]=()=>{ze("selectstart",window,b=>{b.preventDefault()},{once:!0})})},[M("div",{class:S(`${r}-checkbox-box-wrapper`)},[n[1]||(n[1]=_(" ",-1)),M("div",{class:S(`${r}-checkbox-box`)},[_e(De,null,{default:()=>this.indeterminate?(T(),F("div",{key:"indeterminate",class:S(`${r}-checkbox-icon`)},[_(()=>Ke())],2)):(T(),F("div",{key:"check",class:S(`${r}-checkbox-icon`)},[_(()=>Ue())],2))},1024),M("div",{class:S(`${r}-checkbox-box__border`)},null,2)],2)],2),_(()=>f)],46,Ee)})()}});const Z=$e("n-checkbox-group"),Ge={min:Number,max:Number,size:String,options:Array,labelField:{type:String,default:"label"},valueField:{type:String,default:"value"},value:Array,defaultValue:{type:Array,default:null},disabled:{type:Boolean,default:void 0},"onUpdate:value":[Function,Array],onUpdateValue:[Function,Array],onChange:[Function,Array]};var Qe=Y({name:"CheckboxGroup",props:Ge,setup(e){const{mergedClsPrefixRef:l}=O(e),d=q(e),{mergedSizeRef:s,mergedDisabledRef:k}=d,v=K(e.defaultValue),g=I(()=>e.value),i=Q(g,v),r=I(()=>i.value?.length||0),D=I(()=>Array.isArray(i.value)?new Set(i.value):new Set);function m(p,a){const{nTriggerFormInput:f,nTriggerFormChange:n}=d,{onChange:b,"onUpdate:value":C,onUpdateValue:y}=e;if(Array.isArray(i.value)){const u=Array.from(i.value),P=u.findIndex(H=>H===a);p?~P||(u.push(a),y&&t(y,u,{actionType:"check",value:a}),C&&t(C,u,{actionType:"check",value:a}),f(),n(),v.value=u,b&&t(b,u)):~P&&(u.splice(P,1),y&&t(y,u,{actionType:"uncheck",value:a}),C&&t(C,u,{actionType:"uncheck",value:a}),b&&t(b,u),v.value=u,f(),n())}else p?(y&&t(y,[a],{actionType:"check",value:a}),C&&t(C,[a],{actionType:"check",value:a}),b&&t(b,[a]),v.value=[a],f(),n()):(y&&t(y,[],{actionType:"uncheck",value:a}),C&&t(C,[],{actionType:"uncheck",value:a}),b&&t(b,[]),v.value=[],f(),n())}return Ae(Z,{checkedCountRef:r,maxRef:N(e,"max"),minRef:N(e,"min"),valueSetRef:D,disabledRef:k,mergedSizeRef:s,toggleCheckbox:m}),{mergedClsPrefix:l}},render(){const{options:e,labelField:l,valueField:d}=this.$props;return T(),F("div",{class:S(`${this.mergedClsPrefix}-checkbox-group`),role:"group"},[e?(T(),F(G,{key:0},[_(()=>e.map(s=>{const k=s[d];return T(),Be(je,{key:k,value:k,disabled:s.disabled,label:s[l]},null,8,["value","disabled","label"])}))],64)):(T(),F(G,{key:1},[_(()=>this.$slots.default?.())],64))],2)}});export{Qe as C,je as a};
