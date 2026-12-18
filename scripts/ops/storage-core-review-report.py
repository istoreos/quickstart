#!/usr/bin/env python3
"""Build the bounded 29-item review ledger and an offline visual review page."""
import base64
import html
import json
from pathlib import Path
import re

ROOT = Path('docs/product/storage-production-20261130/core-closure-20261207')

# Keep the confirmed requirements/API map; replace historical starting gaps with current evidence.
NOTES = {
 'H01': ('首页紧凑卡及四项菜单、展开/收起、实际目的地通过。', '原生只读96项/20图；当前Web5f895151。', 'final-home-r1/review.json'),
 'H02': ('首页居中单弹窗、型号/容量/真实用量、固定分区与目录分层通过。', '原生四组合；设计与实装图供人工查看。', 'final-home-r1/review.json'),
 'H03': ('文件入口沿用原组件检查与真实/mnt目录交接。外部文件插件内容不属于本验收。', '复用原生交接/返回32项；该入口源码未随根点列表修正变化。', '../ui-coverage-20261205/file-entry-extra2-20261206/README.md'),
 'H04': ('已有EXT4按原UUID保留文件挂载；首页不并列重新格式化。', 'K1真实保留文件重挂、41项/8图；新首页只读复核。', 'K1.md'),
 'H05': ('单一高级入口选中原整盘、滚动/焦点正确，不自动开抽屉。', '最终实装四组合；返回不重新打开动作。', 'final-home-r1/review.json'),
 'H06': ('首页固定空闲范围快捷流程已真实创建128MiB SDB2，保留SDB1。', '四组合原生预检/取消+一次真实apply；23项/5图及8项保全。', 'H06-after.json'),
 'H07': ('实际后端推荐目录、手动/mnt、容量及开机策略独立。', 'H06原生推荐/返回保持；非法路径另有既有回放；不猜设备命名。', 'final-home-create-r1/review.json'),
 'H08': ('false策略真实落盘、普通boot不自动挂载、保留UUID/文件重挂。', 'K1真实boot；H06新分区仅目标enabled=0，旁分区策略保持。', 'K1.md'),
 'H09': ('写前确认/返回、实际结果、失败只查原任务与未知原键保持。', 'H06真实成功；K2a真实部分失败/续作；未知受理的UI按明确回放计。', 'K2.md'),
 'D01': ('整盘、分区、空闲范围及逐级选择/返回已实现；保持真实数据。', '既有原生68项+最终首页高级交接；详情状态回放独立。', '../ui-alignment-20261205/README.md'),
 'D02': ('文件/挂载/使用方分层，目录与主操作收敛；保护范围不改。', 'K1当前挂载/false原生页与K3/K4原生详情；其他原生/回放分项复用。', 'K3-K4.md'),
 'D03': ('GPT数量/容量滑块/命名/4MiB及最终确认前仅草稿。', '复用128/256规划、4K及GPT原生证据；H06最新短入口实写。', '../device-identity-20261205/README.md'),
 'D04': ('选定范围的格式化/删除走原编辑器；要求卸载时失败停止。', '复用原生卸载/删除/再次格式化生命周期；H06只写原空闲范围，未动挂载SDB1。', '../device-identity-20261205/README.md'),
 'D05': ('GPT退出保留草稿背景、两项确认及原上下文返回。', '既有68项及退出/CSS专项；相关组件未改，不再为截图写盘。', '../ui-alignment-20261205/README.md'),
 'V01': ('创建通用卷，无用途选择；精确容量/4MiB/高级设置分层。', '最新实装52项/8图，只有表单及取消，未创建第二个卷。', 'final-create-volume-r1/review.json'),
 'V02': ('默认EXT4并挂载；仅格式化/仅建卷；目录和boot独立。', '最新表单52项/8图；K2a真实raw→EXT4成功/挂载失败→原卷续挂。', 'K2.md'),
 'V03': ('初始化部分失败及扩容部分失败只续剩余阶段；内部根点移回恢复点入口。', 'K2a真实35项/10图；K2b回放61项/20图+历史真扩容/续作；根点实装20项/8图。', 'K2.md'),
 'V04': ('Docker最新页面原生观察/预检取消通过；LightHost所属源码/候选有实现。', '未关闭：LightHost自身Web与兼容runtime未装，Incus接收/原交接续作缺原生验收。已请求工件/专用机。', 'K3-K4.md'),
 'V05': ('普通EXT4无LVM根恢复点；旧EXT4沙箱沿用原模块。', 'K1原生页保护+旧普通EXT4明确回放，未改旧业务。', 'K1.md'),
 'S01': ('可信未格式化LV直接由沙箱模块初始化EXT4/管理挂载/重启核实。', '历史真实开启/原卷续作/LV根boot；新Web原生运行态/受限态及已有明确raw回放。', 'K3-K4.md'),
 'S02': ('首页居中，存储页侧栏，共用原卷/原任务及独立数据范围。', '新实装两机四组合；旧ROM保持拒绝。', 'native-joint-dedicated-r3/review.json'),
 'S03': ('恢复点与普通卷分开；创建/删除/状态/原任务按真实事实。', '历史真实创建删除；新原生列表/创建取消、根点不重复列普通卷；真实30秒刷新保持输入。', 'final-point-projection-r1/review.json'),
 'S04': ('选点恢复需重启；中断只查原任务；已恢复仅清理不重复恢复。', '历史真实恢复/中断/清理；异常UI为明确回放；当前两点不可恢复，未伪造资格或再次restore。', 'K3-K4.md'),
 'S05': ('退出/重开/解除/重置分开；配置不同或未知停止，不自动改写。', '历史独立固件真实维护及故障；新页面原生确认/取消，0维护apply。', 'K3-K4.md'),
 'S06': ('回写修改基础；中断只查原任务，点/原卷保留；特殊文件保持拒绝。', '历史系统专用回写/中断/后续boot；新原生预检/取消，内嵌Docker等限制如实保留。', 'K3-K4.md'),
 'R01': ('返回/取消保持原对象、计划和设置，未确认不写。', 'H06四组合真实预检/取消；K3/K4原生确认返回；K2b未知回放。', 'final-home-create-r1/review.json'),
 'R02': ('焦点、滚动锁、手机无横向溢出及弹层层级保持。', '新首页96/20、创建卷52/8、K3/K4联合与根点20/8。', 'final-home-r1/review.json'),
 'R03': ('后台刷新保留输入/选择/焦点/滚动；未知能力不冒充就绪。', '原生根点自然30秒与K1原生轮询；K2b自然计时/模拟库存明确区分。', 'native-root-poll-r1/review.json'),
 'R04': ('任务阶段、具体错误、未知原键查询及部分结果如实展示。', '真实历史失败任务原生读；K2原卷续作/新任务；H06成功；旧35任务字节保持。', 'H06-after.json'),
}


def main():
    source = Path('docs/product/storage-production-20261130/ui-coverage-20261205/COMPARISON.md').read_text()
    rows = []
    for line in source.splitlines():
        cells = [x.strip() for x in line.strip('|').split('|')]
        if not cells or not re.match(r'^(H0[1-9]|D0[1-5]|V0[1-5]|S0[1-6]|R0[1-4]) ', cells[0]):
            continue
        identifier = cells[0].split()[0]
        current, evidence, link = NOTES[identifier]
        assert (ROOT/link).exists(), link
        rows.append({'id': identifier, 'name': cells[0], 'design': cells[1], 'entry': cells[2], 'current': current,
                     'evidence': evidence, 'link': link, 'status': '未闭环' if identifier == 'V04' else '限定通过', 'human': '待逐项查看'})
    assert len(rows) == 29 and len({r['id'] for r in rows}) == 29
    heading = '''# 完整 A：29 项当前对照与最终人工评审\n\n当前两机Web均为5f895151的同40文件，30.7 backend/guard6d210d92、专用R3保留原手工后端/guard；固件能力不同。API契约和领域实写沿原接口与既有可靠实现，未新增接口或改RAID协议。\n\n**结论：28项有明确范围的自动化/原生/历史组合证据，V04仍未闭环；29项最终人工视觉均待查看。不是完整A已验收。** “限定通过”必须结合该行证据类型阅读，不能把历史实写、当前原生读取、明确UI回放相加称为本轮全部真实执行。\n\n[离线交互看图页](A-REVIEW.html)可筛选29项、切换桌面/手机与明暗，对比已确认设计和实际VM；设计用示例数据，容量/点可用性等不要求等同实际VM。参考截图仅用于评审，不重算原型已验收统计。\n\n| ID / 功能 | 已确认设计 / 原型流程 | 生产入口 / API | 代码与当前差异 | 验收方法与证据类型 | 自动结论 | 人工视觉 |\n| --- | --- | --- | --- | --- | --- | --- |\n'''
    lines = [heading]
    for row in rows:
        values = [row['name'], row['design'], row['entry'], row['current'], row['evidence']+' [记录]('+row['link']+')', row['status'], row['human']]
        lines.append('| '+' | '.join(v.replace('|', '\\|') for v in values)+' |\n')
    lines.append('''\n## 尚未支持或未验证\n\n- V04：兼容LightHost运行时/所属Web实装、Incus原生接收和原交接续作；当前入口不能代替接收成功，缺工件时不删除原生Incus路径或伪造清单。\n- 30.7旧ROM不具备根沙箱协议，保持关闭；实际根闭环只归属兼容专用VM，历史点不借当前安装版本补恢复证明。\n- 物理盘/有序列号物理写、物理掉电、ARM及SDK正式包/升级未在本轮补验；SDK按用户要求跳过。\n- 外部文件插件目录内容及文件写入不属于QuickStart入口交接验证。\n- 回写仍保留内嵌Docker层、未知Overlay语义和特殊文件等既有拒绝，不承诺自动回滚。\n- 测试资源保留：SDB1/K1文件、SDB2/H06新分区、SDC唯一K2小卷、专用原根/点/任务与备份；未自动清理。\n\n## 通过与轮次\n\n[K2逐轮](K2.md)、[K3/K4范围及失败](K3-K4.md)、[任务树](PLAN.md)、[本次总账](README.md)。K5根点列表单元先红后绿；222前端/类型/生产构建通过。部署经原安装器并逐文件核实；最终首页96/20、创建卷52/8、根点20/8、H06原生23/5及保全8项分别记账，不重复累计。原生点自然刷新2/1，前后两机36/13任务及意图/配置/已装字节/挂载保持。\n''')
    (ROOT/'FINAL-MATRIX.md').write_text(''.join(lines))
    (ROOT/'FINAL-MATRIX.json').write_text(json.dumps({'rows': rows, 'fullAAccepted': False, 'openItems': ['V04', 'final-human-visual-review']}, ensure_ascii=False, indent=2)+'\n')
    families = {'home': ('首页分区弹窗', 'home-disk-popup', 'final-home-r1', 'home-blank-part-info'),
                'disks': ('整盘与工作区', 'disks', 'final-home-r1', 'advanced-selection'),
                'pools': ('应用存储与卷', 'pools', 'final-point-projection-r1', 'native-three-application-volumes'),
                'create': ('创建通用卷', 'create-volume', 'final-create-volume-r1', 'create'),
                'sandbox': ('运行中沙箱与点', 'sandbox-running-points', 'native-joint-dedicated-r3', 'K4-home-native-sandbox')}
    images = {}
    for family, (label, ref, folder, real) in families.items():
        images[family] = {'label': label, 'lanes': {}}
        for width in [1440, 390]:
            for theme in ['light', 'dark']:
                tag = str(width)+'-'+theme
                reference = ROOT/('design-running-r1' if family == 'sandbox' else 'design-reference-r1')/(tag+'-'+ref+'.png')
                actual = ROOT/folder/(('dedicated-' if family == 'sandbox' else '')+tag+'-'+real+'.png')
                assert reference.exists() and actual.exists(), (reference, actual)
                images[family]['lanes'][tag] = {key: 'data:image/png;base64,'+base64.b64encode(file.read_bytes()).decode() for key, file in [('reference', reference), ('actual', actual)]}
    payload = json.dumps({'rows': rows, 'images': images}, ensure_ascii=False).replace('<', '\\u003c')
    page = '''<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>QuickStart A 版逐项评审</title><style>
body{font:14px/1.65 system-ui,sans-serif;margin:0;background:#f3f5f9;color:#243148}main{max-width:1500px;margin:auto;padding:24px}h1{font-size:23px}p{max-width:1000px}.notice{border-left:4px solid #d88a20;padding:12px;background:#fff3d8}.tools{display:flex;gap:12px;flex-wrap:wrap;margin:20px 0}select,input,button{font:inherit;min-height:44px;border:1px solid #cad3e2;border-radius:7px;padding:8px 12px;background:white;color:inherit}select:focus-visible,input:focus-visible{outline:3px solid #6575f0}.pair{display:grid;grid-template-columns:1fr 1fr;gap:16px}.pair figure{margin:0;background:white;border:1px solid #d9dfeb;border-radius:10px;padding:12px}.pair img{display:block;width:100%;height:auto}.pair figcaption{font-weight:600;margin-bottom:10px}table{border-collapse:collapse;width:100%;background:white}th,td{text-align:left;border:1px solid #dce2ec;padding:10px;vertical-align:top}th{background:#e8ecf7}tr.open td{background:#fff4df}.table{overflow:auto}small{color:#58677d}a{color:#424fc0}@media(max-width:760px){main{padding:14px}.pair{grid-template-columns:1fr}table{min-width:900px}}
</style><main><h1>QuickStart 硬盘与存储 · A 版逐项评审</h1><p class="notice">完整 A 尚未全部验收：V04 LightHost／Incus 原生接收仍缺兼容运行时；所有项目最终人工视觉均待确认。限定通过必须结合证据范围，不等同本轮重新实写全部业务。</p><p>两机当前 Web：5f895151。设计使用示例数据，实装使用真实 VM；本页仅供看图与逐项核对，无外部请求，也不修改设备或验收记录。</p><div class="tools"><label>页面 <select id="family"></select></label><label>尺寸 <select id="width"><option value="1440">桌面 1440</option><option value="390">手机 390</option></select></label><label>主题 <select id="theme"><option value="light">亮色</option><option value="dark">暗色</option></select></label></div><div class="pair"><figure><figcaption>已确认 A 设计 · 示例数据</figcaption><img id="reference" alt="已确认设计参考"></figure><figure><figcaption>实际已部署页面 · 真实 VM 状态</figcaption><img id="actual" alt="实际部署页面"></figure></div><p><small>运行态沙箱的恢复点可用性、设备容量及卷数量按真实数据展示；设计和实际数据不同不表示可以伪造运行资格。28 项为限定自动证据，V04 尚未闭环。请按 ID 反馈需调整的视觉或交互。</small></p><div class="tools"><input id="search" placeholder="搜索 ID、功能或入口" aria-label="搜索功能"><select id="filter" aria-label="筛选结论"><option value="all">全部 29 项</option><option value="open">只看未闭环</option></select></div><div class="table"><table><thead><tr><th>功能</th><th>设计与流程</th><th>生产入口/API</th><th>当前实现</th><th>证据与边界</th><th>结论</th></tr></thead><tbody id="rows"></tbody></table></div></main><script>const data=PAYLOAD;const el=id=>document.getElementById(id);for(const[k,v]of Object.entries(data.images)){const o=document.createElement('option');o.value=k;o.textContent=v.label;el('family').append(o)}function images(){const v=data.images[el('family').value].lanes[el('width').value+'-'+el('theme').value];el('reference').src=v.reference;el('actual').src=v.actual}for(const id of['family','width','theme'])el(id).onchange=images;function rows(){el('rows').replaceChildren();for(const r of data.rows){if(el('filter').value==='open'&&r.status!=='未闭环')continue;const q=el('search').value.trim().toLowerCase();if(/^[hdvsr][0-9]{2}$/.test(q)?r.id.toLowerCase()!==q:!JSON.stringify(r).toLowerCase().includes(q))continue;const tr=document.createElement('tr');if(r.status==='未闭环')tr.className='open';for(const text of[r.name,r.design,r.entry,r.current,r.evidence,r.status+'；人工待查看']){const td=document.createElement('td');td.textContent=text;tr.append(td)}el('rows').append(tr)}}el('search').oninput=rows;el('filter').onchange=rows;images();rows();</script></html>'''
    (ROOT/'A-REVIEW.html').write_text(page.replace('PAYLOAD', payload))
    print(json.dumps({'rows': len(rows), 'qualified': 28, 'openBusinessItems': ['V04'], 'humanReviewPending': True, 'offlineReviewBytes': (ROOT/'A-REVIEW.html').stat().st_size}))


if __name__ == '__main__':
    main()
