# 存储池卷技术信息独立菜单

| 场景 | 变更与验收 |
| --- | --- |
| 卷详情 | 移除“技术信息与显示名称”折叠区；基础容量、文件系统、挂载位置与使用方仍在详情显示。桌面截图：`./volume-detail-1440.png`（历史产物，已清理） · 手机截图：`./volume-detail-390.png`（历史产物，已清理） |
| 卷列表“⋯”菜单 | 系统管理卷与 LightHost 卷均提供“技术信息”，进入独立抽屉。 |
| 技术资料 | 按真实 quickstart web 的“池与卷状态”“内部组件与原始指标”结构只读展示；原型没有的内核指标明确标为“尚未核实”。桌面截图：`./volume-technical-1440.png`（历史产物，已清理） · 手机截图：`./volume-technical-390.png`（历史产物，已清理） · 展开截图：`./volume-technical-expanded-390.png`（历史产物，已清理） |
| LightHost 卷 | 技术资料可查看，管理归属和未知状态如实显示。截图：`./lighthost-volume-technical-390.png`（历史产物，已清理） |

浏览器检查：`node docs/product/ui-design/storage-volume-technical-review.cjs`；桌面 1440px 与手机 390px 共 8 张截图，无页面错误或写入请求。详情和技术页均无“显示别名”编辑输入；技术页只有只读信息及返回、关闭导航。
