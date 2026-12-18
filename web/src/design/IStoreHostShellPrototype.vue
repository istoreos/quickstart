<template>
  <div class="istore-host-prototype" :class="{'host-menu-open':menuOpen}">
    <div v-if="mobile&&menuOpen" class="host-menu-shade" @click="menuOpen=false"></div>
    <aside class="host-system-menu" :class="{'host-mobile-open':menuOpen}" aria-label="iStoreOS 系统菜单">
      <header class="host-menu-brand"><span>iStoreOS</span><button v-if="mobile" aria-label="关闭系统菜单" @click="menuOpen=false">×</button></header>
      <label class="host-search"><span class="host-sr-only">搜索菜单</span><input v-model="search" type="search" placeholder="搜索菜单" aria-label="搜索菜单"/></label>
      <nav aria-label="系统功能">
        <template v-for="item in filteredItems" :key="item.id">
          <button :class="{selected:item.id==='home'&&route.path==='/',expanded:isOpen(item.id),current:item.id==='storage'&&route.path.startsWith('/storage')}" @click="choose(item)">
            <svg viewBox="0 0 24 24" fill="none" :style="{color:item.color}"><path :d="item.icon"/></svg><span>{{item.label}}</span><svg v-if="item.children" class="host-chevron" viewBox="0 0 24 24" fill="none"><path d="m9 6 6 6-6 6"/></svg>
          </button>
          <div v-if="item.children&&isOpen(item.id)" class="host-submenu"><button v-for="child in item.children" :key="child.path" :class="{selected:childSelected(child.path)}" @click="go(child.path)">{{child.label}}</button></div>
        </template>
        <p v-if="!filteredItems.length" class="host-no-results">没有匹配的菜单</p>
        <button v-if="!search" class="host-logout" disabled><svg viewBox="0 0 24 24" fill="none"><path d="M10 4H4v16h6M9 12h12m-5-5 5 5-5 5"/></svg><span>退出</span></button>
      </nav>
    </aside>
    <div class="host-page-frame">
      <header class="host-topbar">
        <div class="host-mobile-brand"><button aria-label="打开系统菜单" @click="menuOpen=true"><svg viewBox="0 0 24 24" fill="none"><path d="M3 6h18M3 12h18M3 18h18"/></svg></button><span>iStoreOS</span></div>
        <div class="host-top-actions"><a href="https://www.istoreos.com/" target="_blank" rel="noopener noreferrer">iStoreOS官网</a><ThemeSelector/><button v-if="route.path==='/'" data-host-home-settings aria-label="自定义首页" title="模块设置" @click="customize"><ModuleIcon color="#fff"/></button></div>
      </header>
      <slot/>
    </div>
  </div>
</template>

<script setup lang="ts">
import {computed,onMounted,onUnmounted,ref,watch} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import ThemeSelector from '../home/ThemeSelector.vue'
import ModuleIcon from '../components/svg/module.vue'
type Child={label:string;path:string;external?:boolean}
type MenuItem={id:string;label:string;color:string;icon:string;path?:string;children?:Child[]}
const route=useRoute(),router=useRouter(),search=ref(''),menuOpen=ref(false),mobile=ref(false),expanded=ref<string[]>(['storage'])
const items:MenuItem[]=[
 {id:'home',label:'首页',color:'#6571e5',icon:'M3 3h18v18H3zM7 16V9M12 16V6M17 16v-5',path:'/'},
 {id:'wizard',label:'网络向导',color:'#f17c68',icon:'M12 3a7 7 0 0 0-4 13v3h8v-3a7 7 0 0 0-4-13ZM9 22h6M9 11l3 3 3-3',path:'/network'},
 {id:'status',label:'状态',color:'#6774ef',icon:'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',children:[{label:'运行状态',path:'/status'}]},
 {id:'system',label:'系统',color:'#ed8262',icon:'M9 3h6l1 4 4 2v6l-4 2-1 4H9l-1-4-4-2V9l4-2 1-4ZM15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z',children:[{label:'系统设置',path:'/system'}]},
 {id:'store',label:'iStore',color:'#9274dc',icon:'M4 8h16v13H4zM8 8V6a4 4 0 0 1 8 0v2',path:'/istore'},
 {id:'docker',label:'Docker',color:'#3ca2e9',icon:'M3 13h17c0 6-4 8-8 8s-8-2-9-8ZM6 9h3v3H6zM10 9h3v3h-3zM14 9h3v3h-3zM10 5h3v3h-3z',children:[{label:'容器管理',path:'/docker'}]},
 {id:'services',label:'服务',color:'#51bfd2',icon:'M4 8h6v6H4zM14 3h6v6h-6zM14 15h6v6h-6zM10 11h4M12 6h2M12 18h2M12 6v12',children:[{label:'服务设置',path:'/services'}]},
 {id:'storage',label:'网络存储',color:'#df80a7',icon:'M21 5c0 2-4 3-9 3S3 7 3 5s4-3 9-3 9 1 9 3ZM3 5v14c0 2 4 3 9 3s9-1 9-3V5M3 12c0 2 4 3 9 3s9-1 9-3',children:[{label:'硬盘与存储',path:'/storage'},{label:'统一文件共享',path:'/cgi-bin/luci/admin/nas/unishare',external:true},{label:'S.M.A.R.T.',path:'/smart'}]},
 {id:'network',label:'网络',color:'#a481e5',icon:'M9 3h6v6H9zM3 16h6v5H3zM15 16h6v5h-6zM12 9v4M6 16v-3h12v3',children:[{label:'局域网管理',path:'/design/multi-lan'}]},
]
const normalized=(value:string)=>value.toLowerCase().replace(/[.\s]/g,''),filteredItems=computed(()=>items.filter(item=>!search.value||normalized(item.label).includes(normalized(search.value))||item.children?.some(child=>normalized(child.label).includes(normalized(search.value)))))
const isOpen=(id:string)=>Boolean(search.value)||expanded.value.includes(id)
const childSelected=(path:string)=>route.path===path||(path==='/smart'&&route.path.startsWith('/smart/'))
function choose(item:MenuItem){if(item.children)expanded.value=isOpen(item.id)?expanded.value.filter(id=>id!==item.id):[...expanded.value,item.id];else if(item.path)void go(item.path)}
async function go(path:string){menuOpen.value=false;search.value='';if(path.startsWith('/cgi-bin/')){window.location.assign(path);return}await router.push(path);window.scrollTo({top:0,behavior:'auto'})}
function customize(){document.querySelector<HTMLButtonElement>('[data-home-settings]')?.click()}
let media:MediaQueryList
function resize(){mobile.value=media.matches;if(!mobile.value)menuOpen.value=false}
watch(()=>route.path,path=>{if(path.startsWith('/storage')&&!expanded.value.includes('storage'))expanded.value.push('storage');menuOpen.value=false})
onMounted(()=>{media=matchMedia('(max-width:760px)');resize();media.addEventListener('change',resize)})
onUnmounted(()=>media?.removeEventListener('change',resize))
</script>

<style src="./istoreHostShellPrototype.css"></style>
