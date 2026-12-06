import{c as Ae,d as ye,a7 as Fe,p as C,Z as R,s as A,e as ne,X as be,f as we,o as ge,i as pe,m as N,j as g,a8 as oe,n as xe,a9 as Se,aa as ee,ab as Te,ac as He,ad as Oe,Y as Le,ae as he,q as B,w as Me,v as ce,a6 as L}from"./index-CCAUIsME.js";import{c as We}from"./create-ref-setter-C4J8sofl.js";import{p as Ee,f as je,V as Ve,b as Ue,B as qe,r as Ge,a as Pe,P as Xe}from"./Popover-C1vRaRZE.js";import{G as T,O as G,U as q,k as v,p as l,v as y,r as M,w as Ce,u as w,F,S as Ye,i as W,W as U,x as Q,H as z}from"./vendor-vue-BrVSPh_X.js";import{C as Ze}from"./ChevronRight-DEw0f0h8.js";import{h as ve,c as Je}from"./create-DLefnRiD.js";import{u as Qe}from"./use-merged-state-BJuPg9ML.js";import{u as eo}from"./use-keyboard-Bpji6OQL.js";var oo={padding:"4px 0",optionIconSizeSmall:"14px",optionIconSizeMedium:"16px",optionIconSizeLarge:"16px",optionIconSizeHuge:"18px",optionSuffixWidthSmall:"14px",optionSuffixWidthMedium:"14px",optionSuffixWidthLarge:"16px",optionSuffixWidthHuge:"16px",optionIconSuffixWidthSmall:"32px",optionIconSuffixWidthMedium:"32px",optionIconSuffixWidthLarge:"36px",optionIconSuffixWidthHuge:"36px",optionPrefixWidthSmall:"14px",optionPrefixWidthMedium:"14px",optionPrefixWidthLarge:"16px",optionPrefixWidthHuge:"16px",optionIconPrefixWidthSmall:"36px",optionIconPrefixWidthMedium:"36px",optionIconPrefixWidthLarge:"40px",optionIconPrefixWidthHuge:"40px"};function no(e){const{primaryColor:o,textColor2:i,dividerColor:n,hoverColor:r,popoverColor:d,invertedColor:a,borderRadius:c,fontSizeSmall:m,fontSizeMedium:S,fontSizeLarge:P,fontSizeHuge:I,heightSmall:x,heightMedium:K,heightLarge:_,heightHuge:k,textColor3:$,opacityDisabled:D}=e;return{...oo,optionHeightSmall:x,optionHeightMedium:K,optionHeightLarge:_,optionHeightHuge:k,borderRadius:c,fontSizeSmall:m,fontSizeMedium:S,fontSizeLarge:P,fontSizeHuge:I,optionTextColor:i,optionTextColorHover:i,optionTextColorActive:o,optionTextColorChildActive:o,color:d,dividerColor:n,suffixColor:i,prefixColor:i,optionColorHover:r,optionColorActive:Fe(o,{alpha:.1}),groupHeaderTextColor:$,optionTextColorInverted:"#BBB",optionTextColorHoverInverted:"#FFF",optionTextColorActiveInverted:"#FFF",optionTextColorChildActiveInverted:"#FFF",colorInverted:a,dividerColorInverted:"#BBB",suffixColorInverted:"#BBB",prefixColorInverted:"#BBB",optionColorHoverInverted:o,optionColorActiveInverted:o,groupHeaderTextColorInverted:"#AAA",optionOpacityDisabled:D}}const to=Ae({name:"Dropdown",common:ye,peers:{Popover:Ee},self:no});function ro(e){const{textColorBase:o,opacity1:i,opacity2:n,opacity3:r,opacity4:d,opacity5:a}=e;return{color:o,opacity1Depth:i,opacity2Depth:n,opacity3Depth:r,opacity4Depth:d,opacity5Depth:a}}const io={common:ye,self:ro};var ao=C("icon",`
 height: 1em;
 width: 1em;
 line-height: 1em;
 text-align: center;
 display: inline-block;
 position: relative;
 fill: currentColor;
`,[R("color-transition",{transition:"color .3s var(--n-bezier)"}),R("depth",{color:"var(--n-color)"},[A("svg",{opacity:"var(--n-opacity)",transition:"opacity .3s var(--n-bezier)"})]),A("svg",{height:"1em",width:"1em"})]);const lo={...ne.props,depth:[String,Number],size:[Number,String],color:String,component:[Object,Function]},so=T({_n_icon__:!0,name:"Icon",inheritAttrs:!1,props:lo,setup(e){const{mergedClsPrefixRef:o,inlineThemeDisabled:i}=we(e),n=ne("Icon","-icon",ao,io,e,o),r=v(()=>{const{depth:a}=e,{common:{cubicBezierEaseInOut:c},self:m}=n.value;if(a!==void 0){const{color:S,[`opacity${a}Depth`]:P}=m;return{"--n-bezier":c,"--n-color":S,"--n-opacity":P}}return{"--n-bezier":c,"--n-color":"","--n-opacity":""}}),d=i?ge("icon",v(()=>`${e.depth||"d"}`),r,e):void 0;return{mergedClsPrefix:o,mergedStyle:v(()=>{const{size:a,color:c}=e;return{fontSize:je(a),color:c}}),cssVars:i?void 0:r,themeClass:d?.themeClass,onRender:d?.onRender}},render(){const{$parent:e,depth:o,mergedClsPrefix:i,component:n,onRender:r,themeClass:d}=this;return e?.$options?._n_icon__&&be("icon","don't wrap `n-icon` inside `n-icon`"),r?.(),G("i",q(this.$attrs,{role:"img",class:[`${i}-icon`,d,{[`${i}-icon--depth`]:o,[`${i}-icon--color-transition`]:o!==void 0}],style:[this.cssVars,this.mergedStyle]}),n?G(n):this.$slots.default?.())}}),fe=pe("n-dropdown-menu"),te=pe("n-dropdown"),me=pe("n-dropdown-option");var Re=T({name:"DropdownDivider",props:{clsPrefix:{type:String,required:!0}},render(){return l(),y("div",{class:N(`${this.clsPrefix}-dropdown-divider`)},null,2)}});function ue(e,o){return e.type==="submenu"||e.type===void 0&&e[o]!==void 0}function co(e){return e.type==="group"}function Ne(e){return e.type==="divider"}function uo(e){return e.type==="render"}function po(e,o,i){const n=M(e.value);let r=null;return Ce(e,d=>{r!==null&&window.clearTimeout(r),d===!0?i&&!i.value?n.value=!0:r=window.setTimeout(()=>{n.value=!0},o):n.value=!1}),n}var Ie=T({name:"DropdownOption",props:{clsPrefix:{type:String,required:!0},tmNode:{type:Object,required:!0},parentKey:{type:[String,Number],default:null},placement:{type:String,default:"right-start"},props:Object,scrollable:Boolean},setup(e){const o=W(te),{hoverKeyRef:i,keyboardKeyRef:n,lastToggledSubmenuKeyRef:r,pendingKeyPathRef:d,activeKeyPathRef:a,animatedRef:c,mergedShowRef:m,renderLabelRef:S,renderIconRef:P,labelFieldRef:I,childrenFieldRef:x,renderOptionRef:K,nodePropsRef:_,menuPropsRef:k}=o,$=W(me,null),D=W(fe),E=W(Se),Z=v(()=>e.tmNode.rawNode),X=v(()=>{const{value:t}=x;return ue(e.tmNode.rawNode,t)}),re=v(()=>{const{disabled:t}=e.tmNode;return t}),ie=v(()=>{if(!X.value)return!1;const{key:t,disabled:s}=e.tmNode;if(s)return!1;const{value:b}=i,{value:H}=n,{value:se}=r,{value:O}=d;return b!==null?O.includes(t):H!==null?O.includes(t)&&O[O.length-1]!==t:se!==null?O.includes(t):!1}),de=v(()=>n.value===null&&!c.value),ae=po(ie,300,de),le=v(()=>!!$?.enteringSubmenuRef.value),j=M(!1);U(me,{enteringSubmenuRef:j});function V(){j.value=!0}function J(){j.value=!1}function Y(){const{parentKey:t,tmNode:s}=e;s.disabled||m.value&&(r.value=t,n.value=null,i.value=s.key)}function u(){const{tmNode:t}=e;t.disabled||m.value&&i.value!==t.key&&Y()}function p(t){if(e.tmNode.disabled||!m.value)return;const{relatedTarget:s}=t;s&&!ve({target:s},"dropdownOption")&&!ve({target:s},"scrollbarRail")&&(i.value=null)}function h(){const{value:t}=X,{tmNode:s}=e;m.value&&!t&&!s.disabled&&(o.doSelect(s.key,s.rawNode),o.doUpdateShow(!1))}return{labelField:I,renderLabel:S,renderIcon:P,siblingHasIcon:D.showIconRef,siblingHasSubmenu:D.hasSubmenuRef,menuProps:k,popoverBody:E,animated:c,mergedShowSubmenu:v(()=>ae.value&&!le.value),rawNode:Z,hasSubmenu:X,pending:ee(()=>{const{value:t}=d,{key:s}=e.tmNode;return t.includes(s)}),childActive:ee(()=>{const{value:t}=a,{key:s}=e.tmNode,b=t.findIndex(H=>s===H);return b===-1?!1:b<t.length-1}),active:ee(()=>{const{value:t}=a,{key:s}=e.tmNode,b=t.findIndex(H=>s===H);return b===-1?!1:b===t.length-1}),mergedDisabled:re,renderOption:K,nodeProps:_,handleClick:h,handleMouseMove:u,handleMouseEnter:Y,handleMouseLeave:p,handleSubmenuBeforeEnter:V,handleSubmenuAfterEnter:J}},render(){const{animated:e,rawNode:o,mergedShowSubmenu:i,clsPrefix:n,siblingHasIcon:r,siblingHasSubmenu:d,renderLabel:a,renderIcon:c,renderOption:m,nodeProps:S,props:P,scrollable:I}=this;let x=null;if(i){const $=this.menuProps?.(o,o.children);x=(D=>(l(),w(ke,q({key:1},$,{clsPrefix:n,scrollable:this.scrollable,tmNodes:this.tmNode.children,parentKey:this.tmNode.key}),null,16,["clsPrefix","scrollable","tmNodes","parentKey"])))()}const K={class:[`${n}-dropdown-option-body`,this.pending&&`${n}-dropdown-option-body--pending`,this.active&&`${n}-dropdown-option-body--active`,this.childActive&&`${n}-dropdown-option-body--child-active`,this.mergedDisabled&&`${n}-dropdown-option-body--disabled`],onMousemove:this.handleMouseMove,onMouseenter:this.handleMouseEnter,onMouseleave:this.handleMouseLeave,onClick:this.handleClick},_=S?.(o),k=(l(),y("div",q({class:[`${n}-dropdown-option`,_?.class],"data-dropdown-option":!0},_),[g(()=>G("div",q(K,P),[(l(),y("div",{class:N([`${n}-dropdown-option-body__prefix`,r&&`${n}-dropdown-option-body__prefix--show-icon`])},[g(()=>[c?c(o):oe(o.icon)])],2)),(l(),y("div",{"data-dropdown-option":!0,class:N(`${n}-dropdown-option-body__label`)},[a?(l(),y(F,{key:0},[g(()=>a(o))],64)):(l(),y(F,{key:1},[g(()=>oe(o[this.labelField]??o.title))],64))],2)),(l(),y("div",{"data-dropdown-option":!0,class:N([`${n}-dropdown-option-body__suffix`,d&&`${n}-dropdown-option-body__suffix--has-submenu`])},[this.hasSubmenu?(l(),w(so,{key:0},{_:1,default:xe(()=>(l(),w(Ze)))})):g(()=>null)],2))])),this.hasSubmenu?(l(),w(qe,{key:0},{default:()=>[(l(),w(Ve,null,{default:()=>(l(),y("div",{class:N(`${n}-dropdown-offset-container`)},[(l(),w(Ue,{show:this.mergedShowSubmenu,placement:this.placement,to:I&&this.popoverBody||void 0,teleportDisabled:!I},{default:()=>(l(),y("div",{class:N(`${n}-dropdown-menu-wrapper`)},[e?(l(),w(Ye,{key:0,onBeforeEnter:this.handleSubmenuBeforeEnter,onAfterEnter:this.handleSubmenuAfterEnter,name:"fade-in-scale-up-transition",appear:!0},{default:()=>x},1032,["onBeforeEnter","onAfterEnter"])):(l(),y(F,{key:1},[g(()=>x)],64))],2))},1032,["show","placement","to","teleportDisabled"]))],2))},1024))]},1024)):g(()=>null)],16));return m?m({node:k,option:o}):k}}),fo=T({name:"DropdownGroupHeader",props:{clsPrefix:{type:String,required:!0},tmNode:{type:Object,required:!0}},setup(){const{showIconRef:e,hasSubmenuRef:o}=W(fe),{renderLabelRef:i,labelFieldRef:n,nodePropsRef:r,renderOptionRef:d}=W(te);return{labelField:n,showIcon:e,hasSubmenu:o,renderLabel:i,nodeProps:r,renderOption:d}},render(){const{clsPrefix:e,hasSubmenu:o,showIcon:i,nodeProps:n,renderLabel:r,renderOption:d}=this,{rawNode:a}=this.tmNode,c=(l(),y("div",q({class:`${e}-dropdown-option`},n?.(a)),[Q("div",{class:N(`${e}-dropdown-option-body ${e}-dropdown-option-body--group`)},[Q("div",{"data-dropdown-option":!0,class:N([`${e}-dropdown-option-body__prefix`,i&&`${e}-dropdown-option-body__prefix--show-icon`])},[g(()=>oe(a.icon))],2),Q("div",{class:N(`${e}-dropdown-option-body__label`),"data-dropdown-option":!0},[r?(l(),y(F,{key:0},[g(()=>r(a))],64)):(l(),y(F,{key:1},[g(()=>oe(a.title??a[this.labelField]))],64))],2),Q("div",{class:N([`${e}-dropdown-option-body__suffix`,o&&`${e}-dropdown-option-body__suffix--has-submenu`]),"data-dropdown-option":!0},null,2)],2)],16));return d?d({node:c,option:a}):c}}),ho=T({name:"NDropdownGroup",props:{clsPrefix:{type:String,required:!0},tmNode:{type:Object,required:!0},parentKey:{type:[String,Number],default:null}},render(){const{tmNode:e,parentKey:o,clsPrefix:i}=this,{children:n}=e;return l(),y(F,null,[(l(),w(fo,{clsPrefix:i,tmNode:e,key:e.key},null,8,["clsPrefix","tmNode"])),g(()=>n?.map(r=>{const{rawNode:d}=r;return d.show===!1?null:Ne(d)?G(Re,{clsPrefix:i,key:r.key}):r.isGroup?(be("dropdown","`group` node is not allowed to be put in `group` node."),null):(l(),w(Ie,{clsPrefix:i,tmNode:r,parentKey:o,key:r.key},null,8,["clsPrefix","tmNode","parentKey"]))}))],64)}}),vo=T({name:"DropdownRenderOption",props:{tmNode:{type:Object,required:!0}},render(){const{rawNode:{render:e,props:o}}=this.tmNode;return G("div",o,[e?.()])}}),ke=T({name:"DropdownMenu",props:{scrollable:Boolean,showArrow:Boolean,arrowStyle:[String,Object],clsPrefix:{type:String,required:!0},tmNodes:{type:Array,default:()=>[]},parentKey:{type:[String,Number],default:null}},setup(e){const{renderIconRef:o,childrenFieldRef:i}=W(te);U(fe,{showIconRef:v(()=>{const r=o.value;return e.tmNodes.some(d=>{if(d.isGroup)return d.children?.some(({rawNode:c})=>r?r(c):c.icon);const{rawNode:a}=d;return r?r(a):a.icon})}),hasSubmenuRef:v(()=>{const{value:r}=i;return e.tmNodes.some(d=>{if(d.isGroup)return d.children?.some(({rawNode:c})=>ue(c,r));const{rawNode:a}=d;return ue(a,r)})})});const n=M(null);return U(He,null),U(Oe,null),U(Se,n),{bodyRef:n}},render(){const{parentKey:e,clsPrefix:o,scrollable:i}=this,n=this.tmNodes.map(r=>{const{rawNode:d}=r;return d.show===!1?null:uo(d)?(l(),w(vo,{tmNode:r,key:r.key},null,8,["tmNode"])):Ne(d)?(l(),w(Re,{clsPrefix:o,key:r.key},null,8,["clsPrefix"])):co(d)?(l(),w(ho,{clsPrefix:o,tmNode:r,parentKey:e,key:r.key},null,8,["clsPrefix","tmNode","parentKey"])):(l(),w(Ie,{clsPrefix:o,tmNode:r,parentKey:e,key:r.key,props:d.props,scrollable:i},null,8,["clsPrefix","tmNode","parentKey","props","scrollable"]))});return l(),y("div",{class:N([`${o}-dropdown-menu`,i&&`${o}-dropdown-menu--scrollable`]),ref:"bodyRef"},[i?(l(),w(Te,{key:0,contentClass:`${o}-dropdown-menu__content`},{default:()=>n},1032,["contentClass"])):(l(),y(F,{key:1},[g(()=>n)],64)),this.showArrow?(l(),y(F,{key:2},[g(()=>Ge({clsPrefix:o,arrowStyle:this.arrowStyle,arrowClass:void 0,arrowWrapperClass:void 0,arrowWrapperStyle:void 0}))],64)):g(()=>null)],2)}}),mo=C("dropdown-menu",`
 transform-origin: var(--v-transform-origin);
 background-color: var(--n-color);
 border-radius: var(--n-border-radius);
 box-shadow: var(--n-box-shadow);
 position: relative;
 transition:
 background-color .3s var(--n-bezier),
 box-shadow .3s var(--n-bezier);
`,[Le(),C("dropdown-option",`
 position: relative;
 `,[A("a",`
 text-decoration: none;
 color: inherit;
 outline: none;
 `,[A("&::before",`
 content: "";
 position: absolute;
 left: 0;
 right: 0;
 top: 0;
 bottom: 0;
 `)]),C("dropdown-option-body",`
 display: flex;
 cursor: pointer;
 position: relative;
 height: var(--n-option-height);
 line-height: var(--n-option-height);
 font-size: var(--n-font-size);
 color: var(--n-option-text-color);
 transition: color .3s var(--n-bezier);
 `,[A("&::before",`
 content: "";
 position: absolute;
 top: 0;
 bottom: 0;
 left: 4px;
 right: 4px;
 transition: background-color .3s var(--n-bezier);
 border-radius: var(--n-border-radius);
 `),he("disabled",[R("pending",`
 color: var(--n-option-text-color-hover);
 `,[B("prefix, suffix",`
 color: var(--n-option-text-color-hover);
 `),A("&::before","background-color: var(--n-option-color-hover);")]),R("active",`
 color: var(--n-option-text-color-active);
 `,[B("prefix, suffix",`
 color: var(--n-option-text-color-active);
 `),A("&::before","background-color: var(--n-option-color-active);")]),R("child-active",`
 color: var(--n-option-text-color-child-active);
 `,[B("prefix, suffix",`
 color: var(--n-option-text-color-child-active);
 `)])]),R("disabled",`
 cursor: not-allowed;
 opacity: var(--n-option-opacity-disabled);
 `),R("group",`
 font-size: calc(var(--n-font-size) - 1px);
 color: var(--n-group-header-text-color);
 `,[B("prefix",`
 width: calc(var(--n-option-prefix-width) / 2);
 `,[R("show-icon",`
 width: calc(var(--n-option-icon-prefix-width) / 2);
 `)])]),B("prefix",`
 width: var(--n-option-prefix-width);
 display: flex;
 justify-content: center;
 align-items: center;
 color: var(--n-prefix-color);
 transition: color .3s var(--n-bezier);
 z-index: 1;
 `,[R("show-icon",`
 width: var(--n-option-icon-prefix-width);
 `),C("icon",`
 font-size: var(--n-option-icon-size);
 `)]),B("label",`
 white-space: nowrap;
 flex: 1;
 z-index: 1;
 `),B("suffix",`
 box-sizing: border-box;
 flex-grow: 0;
 flex-shrink: 0;
 display: flex;
 justify-content: flex-end;
 align-items: center;
 min-width: var(--n-option-suffix-width);
 padding: 0 8px;
 transition: color .3s var(--n-bezier);
 color: var(--n-suffix-color);
 z-index: 1;
 `,[R("has-submenu",`
 width: var(--n-option-icon-suffix-width);
 `),C("icon",`
 font-size: var(--n-option-icon-size);
 `)]),C("dropdown-menu","pointer-events: all;")]),C("dropdown-offset-container",`
 pointer-events: none;
 position: absolute;
 left: 0;
 right: 0;
 top: -4px;
 bottom: -4px;
 `)]),C("dropdown-divider",`
 transition: background-color .3s var(--n-bezier);
 background-color: var(--n-divider-color);
 height: 1px;
 margin: 4px 0;
 `),C("dropdown-menu-wrapper",`
 transform-origin: var(--v-transform-origin);
 width: fit-content;
 `),A(">",[C("scrollbar",`
 height: inherit;
 max-height: inherit;
 `)]),he("scrollable",`
 padding: var(--n-padding);
 `),R("scrollable",[B("content",`
 padding: var(--n-padding);
 `)])]);const yo={animated:{type:Boolean,default:!0},keyboard:{type:Boolean,default:!0},size:String,inverted:Boolean,placement:{type:String,default:"bottom"},onSelect:[Function,Array],options:{type:Array,default:()=>[]},menuProps:Function,showArrow:Boolean,renderLabel:Function,renderIcon:Function,renderOption:Function,nodeProps:Function,labelField:{type:String,default:"label"},keyField:{type:String,default:"key"},childrenField:{type:String,default:"children"},value:[String,Number]},bo=Object.keys(Pe),wo={...Pe,...yo,...ne.props};var ko=T({name:"Dropdown",inheritAttrs:!1,props:wo,setup(e){const o=M(!1),i=Qe(z(e,"show"),o),n=v(()=>{const{keyField:u,childrenField:p}=e;return Je(e.options,{getKey(h){return h[u]},getDisabled(h){return h.disabled===!0},getIgnored(h){return h.type==="divider"||h.type==="render"},getChildren(h){return h[p]}})}),r=v(()=>n.value.treeNodes),d=M(null),a=M(null),c=M(null),m=v(()=>d.value??a.value??c.value??null),S=v(()=>n.value.getPath(m.value).keyPath),P=v(()=>n.value.getPath(e.value).keyPath),I=ee(()=>e.keyboard&&i.value);eo({keydown:{ArrowUp:{prevent:!0,handler:de},ArrowRight:{prevent:!0,handler:ie},ArrowDown:{prevent:!0,handler:ae},ArrowLeft:{prevent:!0,handler:re},Enter:{prevent:!0,handler:le},Escape:X}},I);const{mergedClsPrefixRef:x,inlineThemeDisabled:K,mergedComponentPropsRef:_}=we(e),k=v(()=>e.size||_?.value?.Dropdown?.size||"medium"),$=ne("Dropdown","-dropdown",mo,to,e,x);U(te,{labelFieldRef:z(e,"labelField"),childrenFieldRef:z(e,"childrenField"),renderLabelRef:z(e,"renderLabel"),renderIconRef:z(e,"renderIcon"),hoverKeyRef:d,keyboardKeyRef:a,lastToggledSubmenuKeyRef:c,pendingKeyPathRef:S,activeKeyPathRef:P,animatedRef:z(e,"animated"),mergedShowRef:i,nodePropsRef:z(e,"nodeProps"),renderOptionRef:z(e,"renderOption"),menuPropsRef:z(e,"menuProps"),doSelect:D,doUpdateShow:E}),Ce(i,u=>{!e.animated&&!u&&Z()});function D(u,p){const{onSelect:h}=e;h&&ce(h,u,p)}function E(u){const{"onUpdate:show":p,onUpdateShow:h}=e;p&&ce(p,u),h&&ce(h,u),o.value=u}function Z(){d.value=null,a.value=null,c.value=null}function X(){E(!1)}function re(){V("left")}function ie(){V("right")}function de(){V("up")}function ae(){V("down")}function le(){const u=j();u?.isLeaf&&i.value&&(D(u.key,u.rawNode),E(!1))}function j(){const{value:u}=n,{value:p}=m;return!u||p===null?null:u.getNode(p)??null}function V(u){const{value:p}=m,{value:{getFirstAvailableNode:h}}=n;let t=null;if(p===null){const s=h();s!==null&&(t=s.key)}else{const s=j();if(s){let b;switch(u){case"down":b=s.getNext();break;case"up":b=s.getPrev();break;case"right":b=s.getChild();break;case"left":b=s.getParent()}b&&(t=b.key)}}t!==null&&(d.value=null,a.value=t)}const J=v(()=>{const{inverted:u}=e,p=k.value,{common:{cubicBezierEaseInOut:h},self:t}=$.value,{padding:s,dividerColor:b,borderRadius:H,optionOpacityDisabled:se,[L("optionIconSuffixWidth",p)]:O,[L("optionSuffixWidth",p)]:ze,[L("optionIconPrefixWidth",p)]:Ke,[L("optionPrefixWidth",p)]:_e,[L("fontSize",p)]:$e,[L("optionHeight",p)]:De,[L("optionIconSize",p)]:Be}=t,f={"--n-bezier":h,"--n-font-size":$e,"--n-padding":s,"--n-border-radius":H,"--n-option-height":De,"--n-option-prefix-width":_e,"--n-option-icon-prefix-width":Ke,"--n-option-suffix-width":ze,"--n-option-icon-suffix-width":O,"--n-option-icon-size":Be,"--n-divider-color":b,"--n-option-opacity-disabled":se};return u?(f["--n-color"]=t.colorInverted,f["--n-option-color-hover"]=t.optionColorHoverInverted,f["--n-option-color-active"]=t.optionColorActiveInverted,f["--n-option-text-color"]=t.optionTextColorInverted,f["--n-option-text-color-hover"]=t.optionTextColorHoverInverted,f["--n-option-text-color-active"]=t.optionTextColorActiveInverted,f["--n-option-text-color-child-active"]=t.optionTextColorChildActiveInverted,f["--n-prefix-color"]=t.prefixColorInverted,f["--n-suffix-color"]=t.suffixColorInverted,f["--n-group-header-text-color"]=t.groupHeaderTextColorInverted):(f["--n-color"]=t.color,f["--n-option-color-hover"]=t.optionColorHover,f["--n-option-color-active"]=t.optionColorActive,f["--n-option-text-color"]=t.optionTextColor,f["--n-option-text-color-hover"]=t.optionTextColorHover,f["--n-option-text-color-active"]=t.optionTextColorActive,f["--n-option-text-color-child-active"]=t.optionTextColorChildActive,f["--n-prefix-color"]=t.prefixColor,f["--n-suffix-color"]=t.suffixColor,f["--n-group-header-text-color"]=t.groupHeaderTextColor),f}),Y=K?ge("dropdown",v(()=>`${k.value[0]}${e.inverted?"i":""}`),J,e):void 0;return{mergedClsPrefix:x,mergedTheme:$,mergedSize:k,tmNodes:r,mergedShow:i,handleAfterLeave:()=>{e.animated&&Z()},doUpdateShow:E,cssVars:K?void 0:J,themeClass:Y?.themeClass,onRender:Y?.onRender}},render(){const e=(n,r,d,a,c)=>{const{mergedClsPrefix:m,menuProps:S}=this;this.onRender?.();const P=S?.(void 0,this.tmNodes.map(x=>x.rawNode))||{},I={ref:We(r),class:[n,`${m}-dropdown`,`${m}-dropdown--${this.mergedSize}-size`,this.themeClass],clsPrefix:m,tmNodes:this.tmNodes,style:[...d,this.cssVars],showArrow:this.showArrow,arrowStyle:this.arrowStyle,scrollable:this.scrollable,onMouseenter:a,onMouseleave:c};return G(ke,q(this.$attrs,I,P))},{mergedTheme:o}=this,i={show:this.mergedShow,theme:o.peers.Popover,themeOverrides:o.peerOverrides.Popover,internalOnAfterLeave:this.handleAfterLeave,internalRenderBody:e,onUpdateShow:this.doUpdateShow,"onUpdate:show":void 0};return l(),w(Xe,Me(this.$props,bo,i),{_:1,trigger:xe(()=>this.$slots.default?.())},16)}});export{ko as D};
