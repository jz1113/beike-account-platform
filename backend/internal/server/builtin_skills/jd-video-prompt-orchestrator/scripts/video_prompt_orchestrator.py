#!/usr/bin/env python3
"""
京东种草视频 Prompt 编排引擎 (video_prompt_orchestrator.py · v1.1.0)
纯 Python 3.9+ 标准库实现，面向 9:16 竖版 14~15s MAGI-2 时间轴直出、全行业 6 部位路由、
纯素面/固有文字硬锁与同 SKU 5 槽位全量防重。
"""
from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from datetime import datetime
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple

VERSION = "1.1.1"

# 周边器材/护理品干扰词（含穿戴词缀但实物属桌面静物/器物）
OBJECT_OVERRIDE_KEYWORDS = (
    "鞋垫", "鞋带", "鞋刷", "鞋架", "鞋柜", "洗鞋", "擦鞋", "鞋拔", "鞋撑",
    "衣架", "挂烫机", "洗衣液", "洗衣凝珠", "洗衣机", "干衣机", "衣物护理",
    "帽子收纳", "帽架", "眼镜盒", "眼镜布", "清洗剂", "手表", "智能手表", "手环", "表带",
)

OBJECT_KEYWORDS = (
    "户外照明", "头灯", "露营灯", "手电", "营地灯", "照明", "探照灯", "强光灯",
    "水杯", "保温杯", "马克杯", "玻璃杯", "茶壶", "茶具", "咖啡壶", "水壶",
    "炉具", "帐篷", "睡袋", "折叠椅", "蛋卷桌", "露营桌", "野餐垫",
    "相机", "云台", "稳定器", "耳机", "音箱", "移动电源", "充电宝", "快充头", "数据线",
    "键盘", "鼠标", "显示器", "手机", "平板", "笔记本", "路由器",
    "空气炸锅", "咖啡机", "电饭煲", "吹风机", "榨汁机", "豆浆机", "吸尘器", "除螨仪",
    "面霜", "精华", "洁面", "洗面奶", "水乳", "保湿喷雾", "爽肤水", "气垫", "粉底", "口红", "防晒霜", "洗发水", "沐浴露", "护手霜",
    "纯牛奶", "牛奶", "面包", "茶叶", "咖啡豆", "白酒", "葡萄酒", "红酒", "啤酒", "洋酒", "饮料", "零食", "火锅底料", "大闸蟹", "牛排",
    "婴幼儿奶粉", "奶粉", "纸尿裤", "成长裤", "奶瓶", "推车", "猫粮", "狗粮", "猫砂", "猫爬架", "积木", "盲盒", "手办", "图书", "绘本",
    "双肩包", "斜挎包", "单肩包", "托特包", "行李箱", "拉杆箱", "登机箱", "背包", "胸包", "腰包",
    "扫地机器人", "扫地机", "洗地机", "空气净化器", "冰箱", "洗衣机", "空调", "电视机", "沙发", "床垫", "茶几", "餐桌",
    "炒锅", "煎锅", "餐具", "黄金戒指", "黄金手链", "黄金项链", "项链", "手链", "手镯", "戒指", "耳环", "耳钉", "吊坠",
    "太阳伞", "晴雨伞", "折叠伞", "雨伞", "吸顶灯", "台灯", "电动车", "摩托车",
    "工具", "器材", "望远镜", "收纳盒", "四件套", "枕头",
)

_FLOOR_OBJECT_KWS = (
    "扫地机器人", "扫地机", "洗地机", "吸尘器", "除螨仪", "冰箱", "洗衣机", "干衣机", "空调", "电视机",
    "空气净化器", "加湿器", "除湿机", "落地扇", "沙发", "床垫", "衣柜", "鞋柜", "餐桌", "茶几",
    "行李箱", "拉杆箱", "登机箱", "猫爬架", "猫砂盆", "宠物窝", "电动车", "摩托车", "自行车", "推车",
    "帐篷", "天幕", "折叠椅", "露营桌", "跑步机",
)

_HANDHELD_OBJECT_KWS = (
    "手机", "平板", "耳机", "相机", "充电宝", "移动电源", "手电", "头灯",
    "水杯", "保温杯", "马克杯", "面霜", "精华", "保湿喷雾", "爽肤水", "口红", "气垫", "粉底", "防晒霜", "护手霜",
    "手表", "智能手表", "黄金戒指", "黄金手链", "手镯", "戒指",
)

OBJECT_FLOOR_VARIANTS: List[Dict[str, str]] = [
    {
        "hook": "主角蹲身或俯身在干净地面空间旁轻触启动商品主体（主体稳居画面垂直 32%～70% 安全区），展现真实的落地体量与低机位运行姿态",
        "detail": "镜头平滑下沉推进至机身侧面结构、滚轮/支撑脚接触地面的稳固细节及表面哑光材质质感，手掌轻拂边缘展现做工，停留 0.8 秒",
        "outro": "镜头缓缓后退拉出周边地板与空间留白比例（底部保留充足安全边距不贴底边），末尾 1 秒平稳定势收尾",
        "sound": "极轻微的地面滚动声或按键触发声与柔和室内环境底噪",
    },
    {
        "hook": "自然窗光斜照在室内木地板或实景地面上的商品主体，呈现 45 度前侧落地空间感与整洁生活质感",
        "detail": "镜头顺滑绕行至正面与侧面交界处特写关键开关、拉杆/把手或材质接缝纹理，单手轻拉测试阻尼顺滑度，停留 0.8 秒",
        "outro": "松手保持商品在实景地面自然静立或顺滑滑行一段后平稳停定，末尾 1 秒柔和定格",
        "sound": "干净的滑轮轻响、卡扣按压声与自然环境音",
    },
    {
        "hook": "低机位中近景从日常居家或户外开阔地面切入，单手自然轻扶或演示核心收纳/工作动作",
        "detail": "镜头推进放大贴地或底座细节结构与材质肌理，手指轻按测试面板/面料张力与回弹，停留 0.8 秒",
        "outro": "镜头平稳回拉至完整落地形态与地面阴影安全区居中定格，末尾 1 秒收尾",
        "sound": "真实物理结构触碰声与轻柔环境底噪",
    },
    {
        "hook": "人物站在地面商品旁轻松完成一次单步日常互动演示（如轻踏、轻推移动或打开卡扣），凸显实用便携与大空间适配",
        "detail": "镜头追踪关键组件顺滑展开/回位与贴地稳定支撑瞬间，停留 0.8 秒看清正面工艺",
        "outro": "人物退回半步让主品稳居地面安全区中心，末尾 1 秒动作平稳收定",
        "sound": "干脆利落的机械推拉与卡扣声",
    },
    {
        "hook": "平视至 30 度俯角对照呈现地面商品与周围生活家具或地面的真实高宽比例尺",
        "detail": "镜头稳步横扫主体正前轮廓、边角防护与接缝走线细节，手指轻点确认结构扎实度，停留 0.8 秒",
        "outro": "定格干净开阔的地面实景构图，底部留白充分不遮挡主品，末尾 1 秒利落收势",
        "sound": "安静舒缓的实景环境自然底噪",
    },
]

NON_WEARABLE_CATEGORY_HINTS = (
    "数码", "手机", "电脑", "办公", "外设", "摄影", "家电", "电器", "厨卫",
    "美妆", "护肤", "个护", "彩妆", "食品", "生鲜", "酒", "饮料", "粮油", "零食",
    "家居", "厨具", "家装", "家清", "母婴", "玩具", "潮玩", "积木", "宠物", "图书",
    "箱包", "皮具", "珠宝", "首饰", "汽车", "工具", "五金", "装备", "照明", "器材",
)

HANDWEAR_KEYWORDS = ("手套", "袖套", "冰袖", "护腕")
COMPOUND_LOWER_KEYWORDS = ("冲锋裤", "羽绒裤", "抓绒裤", "防晒裤", "滑雪裤", "棉裤", "加绒裤", "防水裤")
UPPER_BODY_KEYWORDS = (
    "冲锋衣", "羽绒服", "棉服", "卫衣", "套头衫", "夹克", "风衣", "抓绒衣",
    "皮肤衣", "防晒衣", "防晒服", "马甲", "外套", "上衣", "衬衫", "t恤",
    "针织衫", "毛衣", "开衫", "打底衫", "polo", "背心", "大衣", "西装", "连衣裙",
)
STRICT_HEADWEAR_KEYWORDS = (
    "冷帽", "针织帽", "毛线帽", "渔夫帽", "棒球帽", "鸭舌帽", "遮阳帽", "空顶帽",
    "贝雷帽", "护耳帽", "雷锋帽", "头盔", "骑行帽", "围巾", "丝巾", "披肩",
    "围脖", "头巾", "墨镜", "太阳镜", "骑行眼镜", "防风镜",
)
FOOTWEAR_KEYWORDS = (
    "跑步鞋", "跑鞋", "板鞋", "休闲鞋", "徒步鞋", "登山鞋", "越野鞋", "溯溪鞋",
    "运动鞋", "老爹鞋", "篮球鞋", "帆布鞋", "马丁靴", "雪地靴", "短靴", "凉鞋", "拖鞋", "洞洞鞋", "鞋",
)
LOWER_BODY_KEYWORDS = (
    "运动长裤", "冲锋裤", "卫裤", "休闲裤", "速干裤", "工装裤", "阔腿裤", "束脚裤",
    "牛仔裤", "瑜伽裤", "鲨鱼裤", "打底裤", "九分裤", "短裤", "长裤", "半身裙", "运动短裙", "百褶裙",
    "袜", "护膝", "腿套", "绑腿", "裤",
)

SLOT_THEMES = {
    1: ("痛点体感切入", "刚出门或上手瞬间的直观防风/功能对比体感"),
    2: ("生活场景质感", "自然光线与生活环境里的配色协调与整体轮廓"),
    3: ("细节材质特写", "近距离上手体验面料走线、回弹或核心机械结构"),
    4: ("动态交互实拍", "自然迈步、抬手切换或流畅使用过程展示"),
    5: ("版型与选型对照", "真实身型比例或规格尺寸直观对比呈现"),
}

_SLOT_ZONE_VARIANTS: Dict[str, List[Dict[str, str]]] = {
    "upper_body_zip": [
        {
            "hook": "主角迎风自然整理立领与前襟门襟，中近景展现肩线廓形与防风挡风感",
            "detail": "镜头平滑推近至拉链门襟与袖口压胶工艺处，手指轻抚面料纹理展示防风挺括度，短暂停留 0.8 秒看清真实走线",
            "outro": "镜头缓缓后拉至大半身稳步前行，拉链立领与衣摆保持利落线条，末尾 1 秒定势收尾",
            "sound": "柔和的防风衣料微风轻拂声与轻微门襟拉链质感声",
        },
        {
            "hook": "主角自然站在生活光线中轻拨前侧肩线并环顾前方，展示整体配色与宽松立挺剪裁",
            "detail": "镜头顺滑推近前胸面料色泽与斜插口袋拉链细节，指尖轻按门襟布料展示细密织纹，停留 0.8 秒",
            "outro": "主角随手轻插兜自然微侧半身展示 30 度前侧轮廓，末尾 1 秒从容定格收势",
            "sound": "细腻衣料摩擦声与柔和自然环境微风声",
        },
        {
            "hook": "主角微抬单臂轻拂前身面料展示立体垂感，开镜直接锁定高密表布与领口挺度",
            "detail": "微距推近前片拼接缝线、立领内侧包边与拉链头工艺，拇指轻捏面料回弹感，停留 0.8 秒",
            "outro": "镜头匀速后退至半身放松站姿，正面轮廓干净整齐，末尾 1 秒平稳收尾",
            "sound": "清晰的指尖轻抚布料肌理声与微风声",
        },
        {
            "hook": "主角迈步走向镜头侧前方并自然摆臂，展示动态下肩背与袖管无紧绷的松弛感",
            "detail": "镜头跟随推近前襟立领防风高度与袖口调节贴合感，抬腕展示拉链与袖边物理随动，停留 0.8 秒",
            "outro": "主角缓步停稳微偏头看向一侧，衣摆随之平稳垂落，末尾 1 秒定格收势",
            "sound": "轻快稳健的脚步声与衣料伴随拉链微响",
        },
        {
            "hook": "主角面对镜头正面微俯视展平衣身前幅，中景清晰呈现标准上身比例与衣长落点",
            "detail": "镜头近景扫过领口拉链闭合线、胸前空间与腰臀下摆留余量，手指轻提下摆展示版型包容度，停留 0.8 秒",
            "outro": "主角放松垂臂自然站正微转 25 度展示前侧贴合比例，末尾 1 秒稳妥收尾",
            "sound": "柔和衣物轻响与干净自然环境底噪",
        },
    ],
    "upper_body_crew": [
        {
            "hook": "主角随手理了理前胸圆领下沿与肩线，中近景展现针织/棉质自然柔和的垂坠廓形",
            "detail": "镜头平滑推近前身织纹与圆领罗纹边缘，手指轻按布面展示细腻厚实度与快速回弹，停留 0.8 秒",
            "outro": "镜头缓缓后拉至大半身舒适站姿，整件衣摆平整服帖，末尾 1 秒动作放缓收尾",
            "sound": "轻柔的纯棉衣料摩擦声与轻微脚步声",
        },
        {
            "hook": "主角站在柔光实景里轻拂袖身并自然站定，展现主色调与日常下装的协调层次感",
            "detail": "镜头推近前胸布面与罗纹袖口收边细节，指腹轻捋面料展示柔软亲肤光泽，停留 0.8 秒",
            "outro": "主角微侧身看向斜前方自然微笑，肩线与下摆线条干净耐看，末尾 1 秒柔和收势",
            "sound": "安静舒缓的自然风声与衣物轻声",
        },
        {
            "hook": "主角轻捏前胸面料再松手展示自然弹力回弹，开镜直出材质触感微距锚点",
            "detail": "微距推近圆领锁边车线与腋下肩部平缝走线，指尖慢抚表面毛感与织密纹理，停留 0.8 秒",
            "outro": "镜头后拉呈现前侧 35 度半身造型，轮廓柔软不软塌，末尾 1 秒平稳定格",
            "sound": "指尖轻触织物纹路的细微真实声音",
        },
        {
            "hook": "主角迈开轻快步伐顺路前行，抬手自然轻提手腕展现落肩袖管活动空间",
            "detail": "镜头跟随切换前身中近景，展示内搭领口叠露与下摆罗纹随步伐起伏回正，停留 0.8 秒",
            "outro": "主角缓缓停步正前侧站定，整件穿搭显得轻松松弛，末尾 1 秒自然收尾",
            "sound": "轻巧平缓的脚步声与柔和微风声",
        },
        {
            "hook": "主角站立正前侧 20 度清晰展示衣长与肩宽留白，完整露出前幅圆领与罗纹下摆比例",
            "detail": "镜头平滑拉近对比腰身富余度与圆领包脖松紧感，双手自然微展下摆一秒看清版型，停留 0.8 秒",
            "outro": "主角自然插兜或垂手站稳，身形比例清爽不显臃肿，末尾 1 秒定势收尾",
            "sound": "轻柔衣服褶皱微响与安静环境底噪",
        },
    ],
    "lower_body": [
        {
            "hook": "主角在平整路面稳步迈开步子，中景清晰展现裤型垂顺直筒感（裤脚悬于中下部安全区、不贴底边）",
            "detail": "镜头推近膝部弯折处，手掌轻按裤腿布料展示微弹抗皱与快速回平速度，停留 0.8 秒",
            "outro": "切回舒适站姿微转 30 度展示立体裤管空间，末尾 1 秒落稳收势",
            "sound": "稳健的鞋底触地脚步声与轻柔裤料摩擦声",
        },
        {
            "hook": "主角站定在柔和实景光线中微曲单膝展示裤管垂落感，呈现长裤与上装色系的自然衔接",
            "detail": "镜头拉近侧兜走线与大腿至小腿渐变余量，指尖轻抚表面织纹展示质感，停留 0.8 秒",
            "outro": "主角侧前 35 度漫步两步停稳，裤脚整齐利落留在安全视域内，末尾 1 秒柔和收尾",
            "sound": "细腻织物摆动声与舒适步态声音",
        },
        {
            "hook": "手指轻拉腰头抽绳与前侧裤袋边缘，近景直接呈现裤腰松紧工艺与布料密度",
            "detail": "微距推近裤腰加固车线与膝围防鼓包拼接走线，轻弹布面观察回弹，停留 0.8 秒",
            "outro": "镜头缓缓后退呈现大半身侧面腿型比例，线条笔直干净，末尾 1 秒平稳定势",
            "sound": "清晰的织物轻拍声与轻微环境微风",
        },
        {
            "hook": "主角沿着台阶或平整地面连续轻迈三步，检验跨步时腿部舒展零束缚感",
            "detail": "镜头下移追踪膝部至裤脚收口处随步行晃动回位，停在裤脚安全区，停留 0.8 秒",
            "outro": "主角顺势停步侧身站稳，整体下装轻快不拖地，末尾 1 秒自然定格",
            "sound": "连贯干净的步行脚步声",
        },
        {
            "hook": "主角正前 25 度站定从腰头到裤脚垂直展现裤长与腿围宽窄参考比例",
            "detail": "镜头推进展现腰腹贴合度与臀腿留余空间，手掌轻捋裤侧展示不紧绷松量，停留 0.8 秒",
            "outro": "主角微微换重心站稳展示两侧裤腿对称落点，末尾 1 秒利落收势",
            "sound": "柔和衣料微动声与自然环境音",
        },
    ],
    "footwear": [
        {
            "hook": "主角单脚轻踩地面或踏上低矮台阶（鞋身稳居画面 56%～74% 安全区），呈现中底轻压柔和回弹",
            "detail": "镜头切近侧前 45 度微距，手指轻压鞋面弯折区并轻捏中底侧壁展示缓冲弹性，停留 0.8 秒",
            "outro": "主角轻快迈出两步自然停步，鞋侧轮廓清晰利落，末尾 1 秒平稳定姿收尾",
            "sound": "干净有弹性的鞋底轻踩地面脚步声",
        },
        {
            "hook": "主角站立在自然光线下前后交错双脚展示鞋型配色与侧颜流线轮廓（鞋身留足底部安全边距）",
            "detail": "镜头顺滑贴近鞋头拼接面料与鞋帮包边车线，指腹轻按鞋舌透气网眼，停留 0.8 秒",
            "outro": "双脚并步侧转 35 度展示整鞋上脚视觉显脚瘦效果，末尾 1 秒温和定格",
            "sound": "轻快触地声与微风声",
        },
        {
            "hook": "近景大特写手指按压后跟减震中底，直观呈现按压形变与迅速回弹物理反馈",
            "detail": "微距环扫大底防滑齿纹与鞋面织物透气微孔走线，轻弯前掌展示柔软弧度，停留 0.8 秒",
            "outro": "主角将脚平稳放回地面展现侧前立体鞋身线条，末尾 1 秒稳妥收尾",
            "sound": "轻微鞋底橡胶回弹与触地反馈声",
        },
        {
            "hook": "主角以轻快自然步频连续迈步向前再轻微点地刹停，展现日常暴走抓地稳定性",
            "detail": "低平视中近景捕捉落地瞬间鞋底咬合与后跟包裹防滑稳度，停留 0.8 秒看清鞋腰支撑",
            "outro": "步伐自然减缓单脚微前倾定格，鞋身居中不遮挡底区，末尾 1 秒平稳收势",
            "sound": "清脆节奏均匀的慢走脚步声",
        },
        {
            "hook": "主角正前侧双脚微错开自然落地，对照展现前掌鞋楦宽窄包容度与鞋帮高低落差",
            "detail": "镜头推近系带区与鞋头空间弹性变化，轻动脚趾展示鞋内舒展余量，停留 0.8 秒",
            "outro": "双脚放松踏实平站地面展示正面与斜侧双角度效果，末尾 1 秒利落收势",
            "sound": "柔和踩地微响与安静环境底噪",
        },
    ],
    "headwear": [
        {
            "hook": "主角微风中随手理正帽檐与耳侧贴合度，头肩近景展现暖护头脸又不闷塌的自然戴法",
            "detail": "镜头平滑推近面料或针织纹理，手指轻按边缘或折檐展示蓬松软弹回正，停留 0.8 秒",
            "outro": "主角微偏头看向侧前方柔和微笑，发丝随风轻拂而帽饰稳稳贴合，末尾 1 秒自然收尾",
            "sound": "轻柔自然的微风吹拂声",
        },
        {
            "hook": "主角在柔光实景里侧前站定，展现配饰亮色或质感与整体穿搭色彩的反差点缀效果",
            "detail": "镜头拉近正面走线包边与贴合面部弧度的细节，指尖轻拂绒面或镜框光泽，停留 0.8 秒",
            "outro": "主角舒展放松轻偏头展示 30 度前侧修饰脸型轮廓，末尾 1 秒温柔定势",
            "sound": "极轻微的面料轻蹭与自然微风声",
        },
        {
            "hook": "指尖轻托并微捏帽身/配饰边缘展现厚度与支撑度，微距直接锚定材质精细做工",
            "detail": "镜头特写针脚密度、织物肌理与防滑/松紧调节细节，轻放观察即刻回正形态，停留 0.8 秒",
            "outro": "主角重新戴稳整理顺滑，轮廓饱满不塌陷，末尾 1 秒平稳收尾",
            "sound": "细微织物摩擦与环境轻风声",
        },
        {
            "hook": "主角自然迈步微转头部看向沿途风景，验证配饰活动过程中稳固不滑移",
            "detail": "中近景跟随展现侧面贴合耳廓或鼻梁鼻托支点稳固状态，轻微抬手微调，停留 0.8 秒",
            "outro": "主角缓步停稳正侧 40 度面对自然光收定，末尾 1 秒舒展定格",
            "sound": "轻缓脚步声与柔和风声",
        },
        {
            "hook": "主角正面略微偏 20 度静立，对比展现戴上后帽深/镜框宽度对不同头围脸型的适配度",
            "detail": "镜头拉近两侧发际线包覆余量与边缘余宽，轻轻轻触确认无勒痕，停留 0.8 秒",
            "outro": "主角保持自然放松坐/站姿微微笑看斜前方，末尾 1 秒利落收势",
            "sound": "安静舒缓的日常环境底噪",
        },
    ],
    "handwear": [
        {
            "hook": "双手自然佩戴完成做轻握与舒展五指开合，中近景展示关节弯曲毫无僵硬阻力感",
            "detail": "镜头推近掌心纹理与指尖缝线包边，指尖轻捏户外随身小物件检验防滑抓握力，停留 0.8 秒",
            "outro": "双手自然松弛垂放身侧或轻搭背包肩带，末尾 1 秒稳妥收尾",
            "sound": "轻柔织物揉捏声与微风声",
        },
        {
            "hook": "主角在柔光实景下微举双手调整腕口束口松紧，展现与外套袖口的无缝防漏风拼接",
            "detail": "镜头拉近指背保暖层与腕部贴合线，微张手指展现修手比例与细腻材质感，停留 0.8 秒",
            "outro": "双手随步态轻快落于斜前腰侧，整体佩戴感精致顺手，末尾 1 秒收定",
            "sound": "轻细手套面摩擦声",
        },
        {
            "hook": "近景五指缓缓收拢再张开，微距放大掌心硅胶/颗粒纹理与防风锁边针脚",
            "detail": "手指互相轻揉检验里层亲肤度与外层耐磨弹性回弹，短暂停留 0.8 秒展示质感",
            "outro": "双手平摊展示正反前侧佩戴贴合形态（不含未核实后背结构），末尾 1 秒平稳定格",
            "sound": "清晰实在的皮革或防滑布面揉搓声",
        },
        {
            "hook": "戴着单品自然拉动随身包拉链并稳稳握持随行水杯，验证真实生活灵巧操控体验",
            "detail": "镜头特写拇指食指捏合灵活度，动作干脆无打滑，停留 0.8 秒",
            "outro": "完成后松手自然垂落整理腕口，末尾 1 秒从容收势",
            "sound": "真实拉链或随身物件轻碰声音",
        },
        {
            "hook": "双手平齐伸至中景展示手指长度留白与腕口包裹松量对比参考",
            "detail": "镜头扫过虎口贴合度与指缝剪裁余量，轻弯中指确认无紧绷感，停留 0.8 秒",
            "outro": "双手自然合拢微收于身前安全区，末尾 1 秒利落定格",
            "sound": "轻柔织物摩擦声与环境静噪",
        },
    ],
    "object": [
        {
            "hook": "真实素体手在自然实景中稳稳拿起商品主体（主体稳居画面垂直 30%～66% 安全区），顺手旋开或按下开关触发真实实用功能",
            "detail": "镜头顺滑推近主表面材质纹理、按键接口或瓶身/机身真实物理反馈，手指轻触检验阻尼或质地延展感，停留 0.8 秒",
            "outro": "手部将商品稳妥轻放回桌面或保持 45 度握持展示立体前侧轮廓，末尾 1 秒平稳定势收尾",
            "sound": "清脆真实的开关按键或瓶盖/桌面接触轻响",
        },
        {
            "hook": "自然斜射柔光洒在桌面与商品本体上，主体与日常陪衬小物和谐静置构成真实生活质感画面",
            "detail": "镜头缓缓推进 45 度微距环看表面质感光泽、边缘打磨与机身正面核实文字细节，手指轻托一侧调整角度，停留 0.8 秒",
            "outro": "镜头缓缓回拉定格桌面舒适氛围构图（底部留出充足安全空白不贴底边），末尾 1 秒柔和收尾",
            "sound": "安静舒缓的室内或生活环境自然轻响",
        },
        {
            "hook": "手部直接上提并近距轻抚商品主体表面与结构接口，开镜直出高清微距物理材质反馈",
            "detail": "镜头极近聚焦关键做工处（卡扣咬合/屏幕玻璃通透感/液体或膏体光泽/织物密度），拇指轻按测试回弹与顺滑度，停留 0.8 秒",
            "outro": "手腕微转展现物体清晰前侧立体造型，质感扎实利落，末尾 1 秒稳妥收尾",
            "sound": "清晰的材质触碰微响与开关反馈音",
        },
        {
            "hook": "双手配合完成商品核心日常操作一步流程（轻按开机/开盖/取用或单手稳拎移动），动作干净流畅",
            "detail": "镜头追踪手部按压/旋拧/开启过程的流畅物理联动与顺滑回正瞬间，停留 0.8 秒展示工作状态",
            "outro": "操作完毕将主品轻稳落回中景安全位，末尾 1 秒动作平稳收定",
            "sound": "干净利落的开合与按压操作音",
        },
        {
            "hook": "素体手掌平放商品旁直观对照真实体积大小与单手握持舒适度比例",
            "detail": "镜头平视扫过整机高宽厚或包装规格形态，手指轻托边缘展示轻重手感，停留 0.8 秒看清细节比例",
            "outro": "手部移开让主品清晰居中稳立于安全区中心，末尾 1 秒利落定格",
            "sound": "轻微桌面放下声与安静自然环境声",
        },
    ],
}

DEFAULT_EAST_ASIAN_PERSONAS: Dict[str, List[Dict[str, Any]]] = {
    "male": [
        {
            "asset_uid": "default-male-1",
            "title": "阳光通勤男青年",
            "gender": "male",
            "age_group": "youth",
            "prompt_anchor": "24岁清爽帅气东亚男青年，空气感蓬松微碎黑短发、清澈明亮眉眼与清晰紧致下颌线、干净通透好气色，清爽通勤松弛感",
        },
        {
            "asset_uid": "default-male-2",
            "title": "街头松弛男青年",
            "gender": "male",
            "age_group": "youth",
            "prompt_anchor": "27岁英挺阳光东亚男青年，干练利落层次短碎发、立体剑眉与高挺鼻梁、健康匀净微麦色好气色，高颜值户外街拍感",
        },
        {
            "asset_uid": "default-male-3",
            "title": "稳重都市男轻熟",
            "gender": "male",
            "age_group": "adult",
            "prompt_anchor": "31岁俊朗轻熟东亚型男，蓬松纹理三七偏分黑短发、立体山根与紧致利落下颌线、干净清爽通透肤质，沉稳有型",
        },
        {
            "asset_uid": "default-male-4",
            "title": "清爽学院男青年",
            "gender": "male",
            "age_group": "youth",
            "prompt_anchor": "22岁清隽少年感东亚男青年，蓬松空气感自然碎刘海黑短发、秀挺鼻梁与干净明亮双眸、白净通透好肤质，清爽学院感",
        },
        {
            "asset_uid": "default-male-5",
            "title": "户外徒步男熟龄",
            "gender": "male",
            "age_group": "adult",
            "prompt_anchor": "35岁硬朗儒雅东亚成熟型男，清爽层次微卷黑短发、轮廓分明立体骨相与浓眉朗目、健康匀净好气色，挺拔松弛",
        },
        {
            "asset_uid": "default-male-6",
            "title": "简约日常男青年",
            "gender": "male",
            "age_group": "youth",
            "prompt_anchor": "26岁日系盐系东亚男青年，蓬松空气感齐耳层次黑短发、流畅清瘦脸型与端正立体五官、干净哑光清透肤质，松弛上镜",
        },
    ],
    "female": [
        {
            "asset_uid": "default-female-1",
            "title": "清透通勤女青年",
            "gender": "female",
            "age_group": "youth",
            "prompt_anchor": "23岁清秀高颜值东亚女青年，高颅顶齐肩黑茶色柔顺发配轻盈八字刘海、精致鹅蛋脸与清亮杏眼、清透伪素颜淡妆好气色，松弛上镜",
        },
        {
            "asset_uid": "default-female-2",
            "title": "干练运动女青年",
            "gender": "female",
            "age_group": "youth",
            "prompt_anchor": "25岁明艳阳光东亚女青年，高颅顶元气高马尾配轻柔胎毛碎发、立体清晰眉眼与流畅下颌线、健康红润通透轻妆肤质，元气活力",
        },
        {
            "asset_uid": "default-female-3",
            "title": "知性温婉女轻熟",
            "gender": "female",
            "age_group": "adult",
            "prompt_anchor": "29岁温婉高颜值东亚轻熟女青年，高颅顶温柔低挽发配法式八字微卷碎发、清秀柔和瓜子脸与温润杏眼、细腻清透伪素颜好气色，知性优雅",
        },
        {
            "asset_uid": "default-female-4",
            "title": "率性短发女青年",
            "gender": "female",
            "age_group": "youth",
            "prompt_anchor": "24岁盐系清秀东亚女青年，高颅顶微蓬齐下颌波波短发、清亮精致双眼与秀挺鼻梁、白净细腻哑光淡妆肤质，率性耐看",
        },
        {
            "asset_uid": "default-female-5",
            "title": "优雅轻户外女熟龄",
            "gender": "female",
            "age_group": "adult",
            "prompt_anchor": "34岁优雅冻龄东亚气质女性，高颅顶深栗色柔顺微卷披肩发、柔和紧致鹅蛋轮廓与明亮温和双眸、清透提气色自然淡妆，松弛耐看",
        },
        {
            "asset_uid": "default-female-6",
            "title": "元气日常女青年",
            "gender": "female",
            "age_group": "youth",
            "prompt_anchor": "21岁清甜少女感东亚女青年，高颅顶黑茶长直发微扎半丸子头、小巧精致鹅蛋脸与灵动杏眼、白净细嫩粉润好气色，清纯上镜",
        },
    ],
}

FLOOR_ENV_KEYWORDS = (
    "floor_surface", "floor_stand", "地面落地", "木地板", "地砖", "柔光砖", "地毯", "玄关地面", "客厅地板",
)
DESK_MACRO_ENV_KEYWORDS = (
    "indoor_desk", "desk_macro", "tabletop", "macro_desk",
    "桌面微距", "室内桌面", "桌面台面", "书桌", "办公桌", "茶几", "工作台", "桌角", "手持近景",
)
INDOOR_ENV_KEYWORDS = (
    "indoor", "室内", "窗光", "客厅", "卧室", "玄关", "咖啡馆", "咖啡店", "书桌", "桌面", "台面", "橱柜", "浴室",
)
WIDE_WEARABLE_ENV_KEYWORDS = (
    "outdoor_street", "park_trail", "outdoor_park", "outdoor_nature",
    "城市街景", "街道", "马路", "公园步道", "步道", "广场", "山野", "远景",
)


def _clean_text(v: Any) -> str:
    return re.sub(r"\s+", " ", str(v or "")).strip()


def _compact_cn(text: str, max_chars: int = 96) -> str:
    t = _clean_text(text)
    if len(t) <= max_chars:
        return t
    return t[: max(1, max_chars - 1)].rstrip(" ，。、；;,") + "…"


def _strip_trailing_apparel_size(name: str) -> str:
    cleaned = _clean_text(name)
    if not cleaned:
        return ""
    patterns = (
        r"(?:均码|均号)\s*$",
        r"[（(]?\d{2,3}\s*/\s*\d{2,3}[ABab]?[)）]?\s*$",
        r"\b(?:[2-5]?XL|XXL|XXXL|XXS|XS)\b\s*$",
        r"\b(?:1[5-9]\d|200)\s*(?:cm|CM|码)?\s*$",
        r"(?<=\s)[SMLsml](?:码)?\s*$",
        r"(?<=[\u4e00-\u9fff])[SML]码\s*$",
        r"(?:S|M|L|XL|XXL|XXXL|\d{2,3})码(?![\u4e00-\u9fff])\s*$",
    )
    for _ in range(3):
        prev = cleaned
        for pat in patterns:
            cleaned = re.sub(pat, "", cleaned, flags=re.IGNORECASE).strip(" /-|,，、")
        if cleaned == prev:
            break
    return cleaned


def _clean_product_display_name(anchor: Dict[str, Any], body_zone: str) -> str:
    raw = _clean_text(
        anchor.get("sku_name")
        or anchor.get("product_name")
        or anchor.get("collected_title")
        or ""
    )
    if not raw:
        return {
            "object": "目标实拍商品",
            "footwear": "实拍鞋履",
            "headwear": "实拍帽饰",
            "handwear": "实拍手部穿戴单品",
            "lower_body": "实拍下装单品",
        }.get(body_zone, "实拍服饰单品")

    cleaned = raw
    for pat in (
        r"定制工作服印字\s*logo\b",
        r"定制工作服印字",
        r"定制印字",
        r"可印\s*logo\b",
        r"支持来图定制",
        r"买一送一",
        r"拍一发二",
        r"官方旗舰店",
        r"旗舰店正品",
        r"(?:20)?2[4-9]\s*(?:早春|春季|春夏|夏季|初秋|秋季|秋冬|冬季)?(?:新款|新品|同款)",
    ):
        cleaned = re.sub(pat, " ", cleaned, flags=re.IGNORECASE)
    cleaned = cleaned.replace("象牙白", "暖米白")
    cleaned = _clean_text(cleaned)
    if body_zone in ("upper_body", "lower_body", "headwear", "handwear", "footwear"):
        cleaned = _strip_trailing_apparel_size(cleaned)
    return _compact_cn(cleaned, 48) or "目标实拍商品"


def _parse_strict_bool(val: Any, default: bool = False) -> bool:
    """严格解析布尔值，根治 bool('false') == True 导致的红线锁失效。"""
    if isinstance(val, bool):
        return val
    if isinstance(val, (int, float)):
        return val != 0
    if isinstance(val, str):
        s = val.strip().lower()
        if s in ("true", "1", "yes", "y"):
            return True
        if s in ("false", "0", "no", "n", "", "none", "null"):
            return False
    return default


def _resolve_video_logo_lock(mv: Dict[str, Any]) -> Tuple[bool, Optional[bool], str]:
    """解析上游多视图 Logo 与商品文字真值，正确区分「纯素面无标」与「正标+素背」复合描述。"""
    logo_fact = _compact_cn(mv.get("logo_fact") or mv.get("logoFact") or "", 96)
    has_explicit_flag = "has_visible_logo" in mv or "hasVisibleLogo" in mv
    raw_flag = mv.get("has_visible_logo") if "has_visible_logo" in mv else mv.get("hasVisibleLogo")

    if "plain_surface_locked" in mv:
        plain_locked = _parse_strict_bool(mv.get("plain_surface_locked"), default=False)
        return plain_locked, (_parse_strict_bool(raw_flag, default=(not plain_locked)) if has_explicit_flag and raw_flag is not None else (not plain_locked)), logo_fact

    positive_hints = ("胸标", "刺绣", "字母", "印花", "徽章", "品牌标", "商标", "商品文字", "印有『", "Logo", "logo", "LOGO")
    neg_phrases = ("无外露Logo", "无外露logo", "无Logo", "无logo", "无商标", "无标", "无印花", "无大印花", "无文字", "纯素面")

    if has_explicit_flag and raw_flag is not None:
        has_logo = _parse_strict_bool(raw_flag, default=False)
        if not has_logo:
            return True, False, logo_fact
        return False, True, logo_fact

    if not logo_fact:
        return False, None, ""

    # 逐子句判断是否真有外露标识（如“左胸白色刺绣小标，纯素面无大印花”应判有标）
    clauses = [c.strip() for c in re.split(r"[，,；;。]+", logo_fact) if c.strip()]
    has_positive_clause = False
    for cl in clauses:
        cl_pos = any(k in cl for k in positive_hints)
        if not cl_pos:
            continue
        # 若该子句本身表达的是“无印花/纯素面”，不算正向有标
        if re.search(r"(?:^|[^a-zA-Z])(?:无|没有|不含|未见|纯素面)", cl):
            continue
        has_positive_clause = True
        break

    if has_positive_clause:
        return False, True, logo_fact
    if any(k in logo_fact for k in neg_phrases):
        return True, False, logo_fact
    return False, None, logo_fact


def infer_body_zone(anchor: Dict[str, Any]) -> str:
    cat_l1 = _clean_text(anchor.get("cat_l1"))
    cat_l2 = _clean_text(anchor.get("cat_l2"))
    cat_l3 = _clean_text(anchor.get("cat_l3"))
    name = _clean_text(anchor.get("sku_name") or anchor.get("collected_title") or anchor.get("product_name"))
    cat_joined = f"{cat_l1} {cat_l2} {cat_l3}".strip()

    for text in (name, cat_joined):
        low = text.lower()
        if not low:
            continue
        if any(k in low for k in OBJECT_OVERRIDE_KEYWORDS):
            return "object"
        if any(k in low for k in COMPOUND_LOWER_KEYWORDS):
            return "lower_body"
        if any(k in low for k in OBJECT_KEYWORDS):
            return "object"
        if any(k in low for k in HANDWEAR_KEYWORDS):
            return "handwear"
        if any(k in low for k in FOOTWEAR_KEYWORDS):
            return "footwear"
        if any(k in low for k in STRICT_HEADWEAR_KEYWORDS):
            # 若商品名明确包含上装主词（如“防风冲锋衣带防风帽/遮阳帽檐”），归上装而非帽子
            if any(uk in low for uk in UPPER_BODY_KEYWORDS):
                return "upper_body"
            return "headwear"
        if any(k in low for k in UPPER_BODY_KEYWORDS):
            return "upper_body"
        if any(k in low for k in ("帽子", "帽")):
            return "headwear"
        if any(k in low for k in LOWER_BODY_KEYWORDS):
            return "lower_body"

    if any(k in cat_joined for k in NON_WEARABLE_CATEGORY_HINTS):
        return "object"
    if "配饰" in cat_l3 or "配饰" in cat_l2:
        return "object"
    return "upper_body"


def infer_target_gender(anchor: Dict[str, Any], slot_index: int = 1) -> str:
    sku_name = _clean_text(anchor.get("sku_name") or anchor.get("product_name"))
    collected_title = _clean_text(anchor.get("collected_title"))
    sku_id = _clean_text(anchor.get("sku_id") or "sku")
    h = int(hashlib.md5(sku_id.encode("utf-8")).hexdigest()[:8], 16)
    rotated = "female" if (h + max(0, int(slot_index) - 1)) % 2 == 0 else "male"

    unisex_patterns = ("男女同款", "男女通用", "男女均可", "男女可穿", "情侣款", "中性款", "通用款")
    male_tokens = ("男款", "男士", "男生", "男鞋", "男装", "男子", "男童")
    female_tokens = ("女款", "女士", "女生", "女鞋", "女装", "女子", "女童", "连衣裙", "半身裙", "运动短裙", "百褶裙")

    def _scan_tokens(txt: str) -> Tuple[bool, bool, bool]:
        if not txt:
            return False, False, False
        if any(k in txt for k in unisex_patterns):
            return False, False, True
        hm = any(k in txt for k in male_tokens)
        hf = any(k in txt for k in female_tokens)
        if not hm and not hf:
            # 清理“男/女可穿”类括号后再做单字匹配
            cleaned = re.sub(r"[（(][^（）()]{0,12}(?:男|女)可穿[^（）()]*[)）]", "", txt)
            hm = "男" in cleaned
            hf = "女" in cleaned
        return hm, hf, (hm and hf)

    m_name, f_name, unisex_name = _scan_tokens(sku_name)
    if unisex_name:
        return rotated
    if m_name and not f_name:
        return "male"
    if f_name and not m_name:
        return "female"

    # 再读 props 中的显式性别属性字段，避免混入其他参数说明中的单字噪音
    gender_prop = ""
    props = anchor.get("props")
    if isinstance(props, dict):
        for pk, pv in props.items():
            if any(k in str(pk) for k in ("性别", "适用人群", "对象")):
                gender_prop += f" {pv}"
    m_col, f_col, unisex_col = _scan_tokens(f"{collected_title} {gender_prop}")
    if unisex_col:
        return rotated
    if m_col and not f_col:
        return "male"
    if f_col and not m_col:
        return "female"
    return rotated


def _stable_pick(items: List[Dict[str, Any]], key: str) -> Dict[str, Any]:
    if not items:
        return {}
    h = int(hashlib.md5(key.encode("utf-8")).hexdigest()[:8], 16)
    return items[h % len(items)]


def _infer_object_presentation_mode(anchor: Dict[str, Any]) -> str:
    """细分 object 品类的三种物理展示形态：object_floor（地面落地）/ object_handheld（人物上手）/ object_tabletop（纯桌面）。"""
    joined = _clean_text(
        f"{anchor.get('cat_l3') or ''} {anchor.get('cat_l2') or ''} "
        f"{anchor.get('sku_name') or ''} {anchor.get('product_name') or ''} {anchor.get('collected_title') or ''}"
    ).lower()
    if any(k in joined for k in _FLOOR_OBJECT_KWS):
        return "object_floor"
    if any(k in joined for k in _HANDHELD_OBJECT_KWS):
        return "object_handheld"
    return "object_tabletop"


def _is_env_compatible_with_zone(e: Dict[str, Any], body_zone: str, obj_mode: str = "") -> bool:
    pm = _clean_text(e.get("productMode") or e.get("product_mode")).lower()
    st = _clean_text(e.get("spaceType") or e.get("space_type")).lower()
    car = _clean_text(e.get("carrierType") or e.get("carrier_type")).lower()
    meta_txt = _clean_text(
        f"{st} {car} {e.get('title') or ''} {e.get('description') or ''} "
        f"{e.get('envPromptCn') or e.get('env_prompt_cn') or ''} "
        f"{e.get('placement') or ''} {e.get('shotScale') or e.get('shot_scale') or ''} {e.get('filePath') or e.get('file_path') or ''}"
    ).lower()
    is_floor_env = car == "floor_surface" or any(k in meta_txt for k in FLOOR_ENV_KEYWORDS)
    is_desk_macro = (car in ("tabletop", "handheld_bg") or bool(e.get("isDeskMacro") or e.get("is_desk_macro")) or any(
        k in meta_txt for k in DESK_MACRO_ENV_KEYWORDS
    )) and not is_floor_env
    is_wide_road = any(k in meta_txt for k in WIDE_WEARABLE_ENV_KEYWORDS)

    if body_zone == "object":
        if pm == "wearable" or car == "human_space":
            return False
        if obj_mode == "object_floor":
            # 地面大件严禁落入桌面微距
            if is_desk_macro or car in ("tabletop", "handheld_bg"):
                return False
            return is_floor_env or (pm == "object" and not is_wide_road)
        if is_floor_env:
            return False
        if is_wide_road and not is_desk_macro:
            return False
        if pm == "object":
            return True
        return is_desk_macro or any(k in meta_txt for k in ("桌面", "台面", "露营桌", "营地桌", "室内", "窗台"))

    # 穿戴类严禁站进器物/桌面微距/纯地面摆拍空镜
    if pm == "object" or is_desk_macro or is_floor_env:
        return False
    return True


def _is_indoor_scene(env: Dict[str, Any], body_zone: str) -> bool:
    if body_zone == "object" and "户外" not in _clean_text(env.get("space_type")) and "露营" not in _clean_text(env.get("title")):
        return True
    meta = _clean_text(f"{env.get('space_type') or ''} {env.get('title') or ''}").lower()
    return any(k in meta for k in INDOOR_ENV_KEYWORDS)


def _select_persona(snapshot: Dict[str, Any], gender: str, used_ids: List[str], sku_id: str, slot_index: int) -> Dict[str, Any]:
    personas = snapshot.get("personaCards") or snapshot.get("persona_cards") or []
    if not isinstance(personas, list):
        personas = []
    used_set = {str(x).strip() for x in used_ids if str(x).strip()}
    enabled = [p for p in personas if isinstance(p, dict) and p.get("enabled", True)]

    def match_gender(p: Dict[str, Any]) -> bool:
        pg = _clean_text(p.get("gender")).lower()
        hint_txt = _clean_text(f"{p.get('title') or ''} {p.get('promptAnchor') or p.get('prompt_anchor') or ''}")
        if pg in ("male", "男", "m"):
            return gender == "male"
        if pg in ("female", "女", "f"):
            return gender == "female"
        # 无显式 gender 字段时，用标题/锚点检查以防性别跨配
        has_m = "男" in hint_txt
        has_f = "女" in hint_txt
        if gender == "male":
            return has_m and not has_f
        return has_f and not has_m

    # 严格锁死同性别筛选，绝不抓取异性卡片强行覆写 gender 导致“女脸配男声”
    pool = [p for p in enabled if match_gender(p) and _clean_text(p.get("assetUid") or p.get("asset_uid") or p.get("id")) not in used_set]
    if not pool:
        pool = [p for p in enabled if match_gender(p)]

    if pool:
        picked = _stable_pick(pool, f"{sku_id}:slot{slot_index}")
        prompt_anchor = _clean_text(
            picked.get("promptAnchor")
            or picked.get("prompt_anchor")
            or picked.get("description")
            or picked.get("summary")
        )
        if not prompt_anchor:
            age_s = _clean_text(picked.get("age") or "")
            g_cn = "女性素人" if gender == "female" else "男性素人"
            bone = _clean_text(picked.get("face_bone") or "")
            hair = _clean_text(picked.get("hair") or "")
            expr = _clean_text(picked.get("expression") or "")
            distilled = _clean_text(picked.get("distilled_appearance_cn") or "")
            base_head = distilled or "，".join(x for x in (f"{age_s}东亚{g_cn}" if age_s else f"东亚{g_cn}", bone, hair) if x)
            if expr and expr not in base_head:
                base_head = f"{base_head}，{expr}" if base_head else expr
            prompt_anchor = base_head or _clean_text(picked.get("multiview_prompt_cn") or picked.get("title") or "")
        return {
            "asset_uid": _clean_text(picked.get("assetUid") or picked.get("asset_uid") or picked.get("id")),
            "title": _clean_text(picked.get("title") or picked.get("name")),
            "gender": gender,
            "age_group": _clean_text(picked.get("ageGroup") or picked.get("age_group") or "youth"),
            "prompt_anchor": prompt_anchor,
        }

    # 兜底东亚真实素人库（男女各 6 套，按 sku_id + slot_index 轮转，严禁出现女脸配男声）
    gender_key = "male" if gender == "male" else "female"
    defaults = DEFAULT_EAST_ASIAN_PERSONAS[gender_key]
    base_hash = int(hashlib.md5((sku_id or "sku").encode("utf-8")).hexdigest()[:8], 16)
    start = (base_hash + max(0, int(slot_index) - 1)) % len(defaults)
    rotated = defaults[start:] + defaults[:start]
    available = [p for p in rotated if p["asset_uid"] not in used_set] or rotated
    return dict(available[0])


def _season_street_fallback_desc(month: int) -> str:
    if month in (6, 7, 8):
        return "夏季午后明亮清晰的自然日光与干净城市街边石阶、浅灰建筑立面及疏朗绿荫背景"
    if month in (3, 4, 5):
        return "春日温和漫射日光下的城市清爽街边石阶、浅调建筑外立面与自然街道景深"
    if month in (9, 10):
        return "初秋柔和斜射暖光下的干净城市街边步道、灰调建筑外立面与微虚化街景"
    return "冬季午后柔和斜射日光下的干净城市街边石阶与灰调建筑外立面，背景微虚化"


def _infer_video_target_style_vibe(anchor: Optional[Dict[str, Any]], body_zone: str) -> str:
    if not isinstance(anchor, dict):
        return ""
    txt = _clean_text(
        f"{anchor.get('cat_l3') or ''} {anchor.get('sku_name') or ''} {anchor.get('collected_title') or ''}"
    ).lower()
    if any(k in txt for k in ("冲锋衣", "登山", "徒步", "露营", "帐篷", "户外", "溯溪", "钓鱼", "滑雪")):
        return "outdoor_gorpcore"
    if any(k in txt for k in ("跑步", "训练", "健身", "瑜伽", "篮球", "羽毛球", "网球", "足球", "球鞋", "泳衣", "运动")):
        return "sport_energetic"
    if any(k in txt for k in ("睡衣", "家居", "拖鞋", "家纺", "床品", "被套", "毛毯", "抱枕", "沙发")):
        return "cozy_home"
    if any(k in txt for k in ("键盘", "鼠标", "耳机", "音响", "水杯", "保温杯", "护肤", "面霜", "洗面奶", "台灯", "显示器", "电脑", "平板")):
        return "desk_minimal"
    if any(k in txt for k in ("衬衫", "西装", "风衣", "大衣", "通勤", "乐福鞋", "皮鞋", "德训鞋", "斜挎包")):
        return "urban_cleanfit"
    return ""


def _infer_video_target_camera_height(body_zone: str, obj_mode: str = "") -> str:
    if obj_mode == "object_floor" or body_zone == "footwear":
        return "ground_low"
    if body_zone == "object":
        return "desk_45"
    return ""


def _select_env_sheet(
    snapshot: Dict[str, Any],
    body_zone: str,
    used_groups: List[str],
    sku_id: str,
    slot_index: int,
    month: int,
    obj_mode: str = "",
    anchor: Optional[Dict[str, Any]] = None,
) -> Dict[str, Any]:
    envs = snapshot.get("envSheets") or snapshot.get("env_sheets") or []
    if not isinstance(envs, list):
        envs = []
    used_set = {str(x).strip() for x in used_groups if str(x).strip()}
    enabled = [e for e in envs if isinstance(e, dict) and e.get("enabled", True)]
    compatible = [e for e in enabled if _is_env_compatible_with_zone(e, body_zone, obj_mode=obj_mode)]

    def env_group(e: Dict[str, Any]) -> str:
        return _clean_text(e.get("sceneGroupId") or e.get("scene_group_id") or e.get("groupId") or e.get("assetUid") or e.get("asset_uid"))

    def is_winter_friendly(e: Dict[str, Any]) -> bool:
        if month not in (11, 12, 1, 2):
            return True
        gfr = e.get("greenFoliageRatio") or e.get("green_foliage_ratio") or 0
        try:
            return float(gfr) <= 0.36
        except (TypeError, ValueError):
            return True

    pool = [e for e in compatible if env_group(e) not in used_set and is_winter_friendly(e)]
    if not pool:
        pool = [e for e in compatible if env_group(e) not in used_set]
    if not pool:
        pool = compatible

    if pool:
        if anchor is not None:
            tgt_height = _infer_video_target_camera_height(body_zone, obj_mode=obj_mode)
            tgt_vibe = _infer_video_target_style_vibe(anchor, body_zone)
            if tgt_height == "ground_low":
                no_flatlay = [e for e in pool if _clean_text(e.get("cameraHeightMode") or e.get("camera_height_mode")).lower() != "top_flatlay"]
                if no_flatlay:
                    pool = no_flatlay
            elif tgt_height in ("desk_45", "top_flatlay"):
                no_ground = [e for e in pool if _clean_text(e.get("cameraHeightMode") or e.get("camera_height_mode")).lower() != "ground_low"]
                if no_ground:
                    pool = no_ground
            if tgt_vibe:
                same_vibe = [e for e in pool if _clean_text(e.get("styleVibe") or e.get("style_vibe")).lower() == tgt_vibe]
                if same_vibe:
                    pool = same_vibe
            if tgt_height:
                same_h = [e for e in pool if _clean_text(e.get("cameraHeightMode") or e.get("camera_height_mode")).lower() == tgt_height]
                if same_h:
                    pool = same_h
        picked = _stable_pick(pool, f"{sku_id}:env:{slot_index}:{body_zone}")
        return {
            "asset_uid": _clean_text(picked.get("assetUid") or picked.get("asset_uid") or picked.get("id")),
            "scene_group_id": env_group(picked),
            "space_type": _clean_text(picked.get("spaceType") or picked.get("space_type") or ("室内桌面" if body_zone == "object" else "城市街景")),
            "style_vibe": _clean_text(picked.get("styleVibe") or picked.get("style_vibe")).lower(),
            "camera_height_mode": _clean_text(picked.get("cameraHeightMode") or picked.get("camera_height_mode")).lower(),
            "title": _clean_text(picked.get("title") or picked.get("description") or "真实日常实景空镜"),
            "file_url": _clean_text(picked.get("fileUrl") or picked.get("file_url") or ""),
            "local_path": _clean_text(picked.get("localPath") or picked.get("local_path") or ""),
        }

    if body_zone == "object":
        if obj_mode == "object_floor":
            return {
                "asset_uid": "",
                "scene_group_id": f"fallback-floor-{slot_index}",
                "space_type": "室内地面落地",
                "title": "柔和自然窗光下的室内浅木地板墙角与留白落地空间，底部地板纹理清晰自然",
                "file_url": "",
                "local_path": "",
            }
        return {
            "asset_uid": "",
            "scene_group_id": f"fallback-desk-{slot_index}",
            "space_type": "室内桌面",
            "title": "柔和自然窗光下的原木日常桌面，桌角点缀简约水杯与手账本等生活陪衬，留出主品居中空位",
            "file_url": "",
            "local_path": "",
        }
    return {
        "asset_uid": "",
        "scene_group_id": f"fallback-street-{slot_index}",
        "space_type": "城市街景",
        "title": _season_street_fallback_desc(month),
        "file_url": "",
        "local_path": "",
    }


def _resolve_video_accessory_clause(anchor: Dict[str, Any], body_zone: str) -> str:
    """生成视频兼容的非遮脸日常随身配饰（支持显式传入 accessory_hint_cn，严禁遮挡闭唇口型或与主品帽/眼镜冲突）。"""
    if body_zone == "object":
        return ""
    sku_txt = _clean_text(f"{anchor.get('sku_name') or ''} {anchor.get('cat_l3') or ''}")
    explicit = _clean_text(anchor.get("accessory_hint_cn") or "")
    if explicit:
        # 清洗与部位/闭唇检查冲突的词
        if body_zone == "headwear" and any(k in explicit for k in ("帽", "发顶")):
            return ""
        if "口罩" in explicit:
            return ""
        if any(k in sku_txt for k in ("眼镜", "墨镜")) and any(k in explicit for k in ("眼镜", "墨镜")):
            return ""
        return _compact_cn(explicit, 26)
    return ""


def _build_stage1_keyframe_prompt(
    anchor: Dict[str, Any],
    mv: Dict[str, Any],
    body_zone: str,
    persona: Dict[str, Any],
    env: Dict[str, Any],
    slot_index: int,
    accessory_hint_cn: str = "",
) -> str:
    prod_name = _clean_product_display_name(anchor, body_zone)
    plain_locked, has_logo, logo_fact = _resolve_video_logo_lock(mv)
    mv_summary = _compact_cn(mv.get("summary") or "保持图1所示唯一款式、颜色与材质细节", 110)
    has_back = _parse_strict_bool(mv.get("has_back") if "has_back" in mv else mv.get("hasBack", False), default=False)
    theme_title, theme_desc = SLOT_THEMES.get(slot_index, SLOT_THEMES[1])
    is_indoor = _is_indoor_scene(env, body_zone)

    if plain_locked:
        logo_rule = "【纯素面零标硬锁】上游已核实该商品表面纯素面无外露Logo、胸标或字母印花，严禁凭空生成任何徽标、文字或图案"
    elif has_logo and logo_fact:
        logo_rule = f"【固有标识/文字原位保真锁】{logo_fact}（所有字母、数字与位置必须与图1完全一致，不删字不篡改）"
    elif logo_fact:
        logo_rule = f"外观与标识细节：{logo_fact}"
    else:
        logo_rule = "严格保持图1商品固有外观与原位标识，不新增不存在的图案"

    env_ref = "参考图2所示实景空间的真实光线、透视与色调" if (env.get("file_url") or env.get("local_path")) else f"真实自然实景：{env['title']}"
    obj_mode = _infer_object_presentation_mode(anchor) if body_zone == "object" else ""
    if body_zone == "object":
        if obj_mode == "object_floor":
            subject_line = (
                f"将图1纯白底多视图中的核心商品「{prod_name}」自然落地摆放在{env_ref}的地面黄金视觉区，"
                "保持真实体量比例与清晰落地投影，人物可站/蹲于旁侧轻触演示并保持地面真实接触感。"
            )
        elif obj_mode == "object_handheld":
            subject_line = (
                f"将图1纯白底多视图中的核心商品「{prod_name}」自然置入{env_ref}中，"
                "由真实自然比例的手部稳稳握持或轻托展示（或稳妥置于桌面近景区）。"
            )
        else:
            subject_line = (
                f"将图1纯白底多视图中的核心商品「{prod_name}」自然置入{env_ref}中，"
                "由真实自然比例的手部轻轻握持或稳妥摆放在桌面黄金视觉区。"
            )
    else:
        acc_part = f"（搭配{accessory_hint_cn}）" if accessory_hint_cn else ""
        subject_line = (
            f"出镜人物采用小红书头部顶流穿搭博主真实手机生图设定（8.8~9.2分明星级立体精致神颜 × 100%真实iPhone原相机质感，非磨皮塑料网红脸）：{persona['prompt_anchor']}，完整自然穿搭图1多视图中的主商品「{prod_name}」，"
            f"并配齐协调日常下装/内搭与鞋履{acc_part}，人物以真实生活抓拍姿态处于" + env_ref + "中。"
        )

    if not has_back:
        back_rule = "当前商品无背面实证（has_back=false），必须采用正面或前侧 30~45 度构图，严禁人物背对镜头或露出后背。"
    elif plain_locked:
        back_rule = "严格还原图1已核实的版型结构与纯素面外观，不凭空添加未见图案。"
    else:
        back_rule = "严格还原图1已核实的款式细节与原有位置比例。"

    surface_word = "地面" if obj_mode == "object_floor" else "桌面"
    light_desc = (
        f"iPhone 26mm 原生相机实拍质感，柔和自然室内窗光、真实肌肤与物体质感及{surface_word}自然接触投影。"
        if is_indoor
        else "iPhone 26mm 原生相机实拍质感，自然日光肤色、真实布料纹理与地面接触阴影。"
    )
    scene_theme = f"室内柔和窗光下的真实居家/{surface_word}氛围" if is_indoor and body_zone == "object" else theme_desc

    return (
        f"【9:16 竖版手机实拍定妆首镜 · {theme_title}】"
        f"{subject_line}"
        f"商品视觉事实锁定：{mv_summary}；{logo_rule}；{back_rule}"
        f"场景氛围：{scene_theme}。{light_desc}"
        "【竖版安全区构图铁律】整幅 9:16 画面的主体核心卖点或主商品必须稳居垂直 18%～76% 黄金视域内，画面最底部 22% 仅作自然地面或桌面景深延伸（避开电商左下角商品挂载卡遮挡）。"
        "【硬性禁止】严禁保留图1白底展板边框、分隔线或文字标签；严禁画面中叠加任何外挂字幕、营销花字、水印、价格牌；人物保持自然闭唇微笑或垂眸专注，严禁张嘴说话。"
    )


def _upper_body_has_collar_zip(anchor: Dict[str, Any], mv: Dict[str, Any]) -> bool:
    props = anchor.get("props")
    prop_text = json.dumps(props, ensure_ascii=False) if isinstance(props, (dict, list)) else _clean_text(props)
    joined = _clean_text(
        f"{anchor.get('sku_name') or ''} {anchor.get('collected_title') or ''} "
        f"{anchor.get('cat_l3') or ''} {mv.get('summary') or ''} {prop_text}"
    )
    if any(k in joined for k in ("圆领", "套头", "圆领卫衣", "套头衫", "t恤", "T恤", "针织衫", "毛衣", "打底衫")):
        if not any(k in joined for k in ("立领", "拉链", "开衫", "半拉链", "门襟")):
            return False
    return any(k in joined for k in ("立领", "拉链", "开衫", "门襟", "冲锋衣", "风衣", "夹克", "羽绒服", "棉服"))


def _build_magi2_timeline_prompt(
    anchor: Dict[str, Any],
    mv: Dict[str, Any],
    body_zone: str,
    slot_index: int,
    audio_mode: str,
    env: Dict[str, Any],
) -> str:
    prod_name = _clean_product_display_name(anchor, body_zone)
    has_back = _parse_strict_bool(mv.get("has_back") if "has_back" in mv else mv.get("hasBack", False), default=False)
    plain_locked, has_logo, logo_fact = _resolve_video_logo_lock(mv)
    is_indoor = _is_indoor_scene(env, body_zone)

    variant_key = body_zone
    if body_zone == "upper_body":
        variant_key = "upper_body_zip" if _upper_body_has_collar_zip(anchor, mv) else "upper_body_crew"
    if body_zone == "object" and _infer_object_presentation_mode(anchor) == "object_floor":
        variants = OBJECT_FLOOR_VARIANTS
    else:
        variants = _SLOT_ZONE_VARIANTS.get(variant_key, _SLOT_ZONE_VARIANTS["object"])
    prim = dict(variants[(max(1, min(5, slot_index)) - 1) % len(variants)])

    if is_indoor:
        prim["sound"] = re.sub(r"户外微风(?:轻拂)?声?", "柔和室内环境底噪", prim["sound"])
        if body_zone != "object":
            prim["hook"] = prim["hook"].replace("微风中", "室内自然窗光下").replace("户外", "室内")

    garment_lock_clause = (
        "服装拉链开合高度与随身道具状态在 0~15 秒内保持单一锁定不变"
        if variant_key == "upper_body_zip"
        else (
            "服装领口、衣摆形态与随身道具状态在 0~15 秒内保持单一锁定不变"
            if body_zone != "object"
            else "主品放置位置、组件形态与单手道具在 0~15 秒内保持单一锁定不变"
        )
    )
    theme_title, _ = SLOT_THEMES.get(slot_index, SLOT_THEMES[1])

    if plain_locked:
        logo_guard = "纯素面无任何外露Logo/胸标/印花，绝不乱造图案；请专注于面料纹理与版型轮廓细节"
    elif has_logo and logo_fact:
        logo_guard = f"固有标识/文字真值：{logo_fact}，全片逐字保真不变形"
    elif logo_fact:
        logo_guard = logo_fact
    else:
        logo_guard = "严格保持图1商品固有外观与原有细节不变"

    back_guard = (
        "【缺背禁转锁】全片镜头与人物朝向严格保持正面至 45 度斜侧范围内，严禁 180 度转身露背或呈现未核实背面。"
        if not has_back
        else "保持图1所示商品各视角结构与配色绝对一致。"
    )
    mouth_guard = (
        "【画外音闭唇锁】全片采用后期画外音配音，出镜人物全程保持自然闭唇放松神态或微笑，严禁张嘴说话、严禁对口型。"
        if audio_mode == "voiceover"
        else "人物全程保持自然闭唇松弛状态，严禁张嘴说话。"
    )

    subtitle_guard = (
        "严禁在画面内叠加或生成任何外挂字幕、营销花字、角标、价格标签、水印或分格拼图线；"
        if not plain_locked
        else "严禁在画面内生成任何字幕、花字、角标、价格标签、水印或分格拼图线；"
    )
    if has_logo and logo_fact:
        subtitle_guard = (
            "严禁在画面内叠加或生成任何外挂字幕、营销花字、角标、价格标签、水印或分格拼图线"
            "（仅原位保留图1已核实的商品固有印刷文字或Logo）；"
        )

    return (
        f"以图2的 9:16 实景构图与人物/环境为起始视觉锚点，严格锁定图1多视图中的主商品「{prod_name}」款式、颜色与材质细节（{logo_guard}），"
        f"生成 15 秒连续流畅的 1080P 竖版真实手机种草短视频（主题：{theme_title}）。\n"
        f"[0.0s-3.5s] 黄金前3秒动作钩子：{prim['hook']}，动作干脆自然、不拖沓。\n"
        f"[3.5s-10.0s] 核心卖点微距因果：{prim['detail']}，全程保留真实的物理惯性与触感反馈，绝不凭空编造图1未出现的部件或装饰。\n"
        f"[10.0s-15.0s] 实景自然收势：{prim['outro']}。\n"
        f"声音与硬约束：同期环境音保留{prim['sound']}，清晰自然无旁人说话杂音。{back_guard}{mouth_guard}"
        f"{subtitle_guard}{garment_lock_clause}；主商品与手部展示始终位于画面垂直 18%～76% 安全区，绝不贴底边被遮挡。"
    )


def orchestrate(payload: Dict[str, Any]) -> Dict[str, Any]:
    anchor = payload.get("sku_fact_anchor") if isinstance(payload.get("sku_fact_anchor"), dict) else {}
    mv = payload.get("multiview_meta") if isinstance(payload.get("multiview_meta"), dict) else {}
    history = payload.get("sku_history") if isinstance(payload.get("sku_history"), dict) else {}
    snapshot = payload.get("visual_assets_snapshot") if isinstance(payload.get("visual_assets_snapshot"), dict) else {}

    slot_index = int(payload.get("slot_index") or 1)
    if slot_index < 1 or slot_index > 5:
        slot_index = 1
    audio_mode = _clean_text(payload.get("audio_mode") or "voiceover").lower()
    if audio_mode not in ("voiceover", "ambient_bgm"):
        audio_mode = "voiceover"

    sku_id = _clean_text(anchor.get("sku_id") or payload.get("sku_id") or "sku")
    body_zone = infer_body_zone(anchor)
    gender = infer_target_gender(anchor, slot_index=slot_index)
    month = int(payload.get("month") or datetime.now().month)

    used_personas = history.get("used_persona_ids") or []
    used_envs = history.get("used_env_groups") or []

    persona = _select_persona(snapshot, gender, used_personas, sku_id, slot_index)
    obj_mode = _infer_object_presentation_mode(anchor) if body_zone == "object" else ""
    env = _select_env_sheet(snapshot, body_zone, used_envs, sku_id, slot_index, month, obj_mode=obj_mode, anchor=anchor)

    acc_hint = _resolve_video_accessory_clause({**anchor, "accessory_hint_cn": payload.get("accessory_hint_cn") or anchor.get("accessory_hint_cn") or ""}, body_zone)
    stage1_prompt = _build_stage1_keyframe_prompt(anchor, mv, body_zone, persona, env, slot_index, accessory_hint_cn=acc_hint)
    timeline_prompt = _build_magi2_timeline_prompt(anchor, mv, body_zone, slot_index, audio_mode, env)
    theme_title, _ = SLOT_THEMES.get(slot_index, SLOT_THEMES[1])

    return {
        "version": VERSION,
        "status": "OK",
        "slot_index": slot_index,
        "direction_tag": theme_title,
        "body_zone": body_zone,
        "target_gender": persona.get("gender") or gender,
        "target_age_group": persona.get("age_group") or "youth",
        "audio_mode": audio_mode,
        "selected_persona": persona,
        "selected_env": env,
        "stage1_keyframe_plan": {
            "aspect_ratio": "9:16",
            "resolution": "2K",
            "prompt": stage1_prompt,
        },
        "magi2_timeline_prompt": timeline_prompt,
        "duration_sec": 15,
        "aspect_ratio": "9:16",
        "resolution": "1080P",
        "enhance_prompt": False,
        "generate_audio": True,
    }


def _strip_prohibition_clauses(text: str) -> str:
    """剔除 '严禁…'/'绝不…'/'禁止…' 等负向约束子句后再检测违规动作词，防止自身约束条款误伤。"""
    parts = re.split(r"[。！？\n；;]+", text)
    kept = []
    for p in parts:
        ps = p.strip()
        if not ps:
            continue
        if re.match(r"^(?:【[^】]+】)?\s*(?:严禁|禁止|绝不|切勿|不得|不要)", ps):
            continue
        # 也剥除“，严禁...”尾部从句
        ps = re.sub(r"[，,]\s*(?:严禁|禁止|绝不|切勿|不得|不要)[^，,。；;]*", "", ps)
        if ps.strip():
            kept.append(ps)
    return "\n".join(kept)


def check_timeline(payload: Dict[str, Any]) -> Dict[str, Any]:
    prompt = _clean_text(payload.get("magi2_timeline_prompt") or payload.get("prompt"))
    mv = payload.get("multiview_meta") if isinstance(payload.get("multiview_meta"), dict) else {}
    has_back = _parse_strict_bool(mv.get("has_back") if "has_back" in mv else mv.get("hasBack", False), default=False)
    plain_locked, _, _ = _resolve_video_logo_lock(mv)
    audio_mode = _clean_text(payload.get("audio_mode") or "voiceover").lower()
    require_full = _parse_strict_bool(payload.get("require_full_guards"), default=False) or len(prompt) >= 120

    errors: List[str] = []
    for seg in ("[0.0s-3.5s]", "[3.5s-10.0s]", "[10.0s-15.0s]"):
        if seg not in prompt:
            errors.append(f"缺少时间轴分段标记 {seg}")

    positive_body = _strip_prohibition_clauses(prompt)

    if not has_back:
        bad_back = re.search(
            r"(?:180度转身|转身露出?后背|转身展示后背|背对镜头(?:展示背面|站立|走)|完整转背|"
            r"镜头切至(?:后背|背面)|展示(?:商品)?(?:后背大?印花|背部图案|后贴袋|背部特写))",
            positive_body,
        )
        if bad_back:
            errors.append(f"has_back=false 时严禁出现转背/露背动作词「{bad_back.group(0)}」")

    if audio_mode == "voiceover":
        bad_mouth = re.search(
            r"(?:对着镜头开口说话|面对镜头开口(?:说话|介绍|讲解)|张嘴(?:念台词|说话|讲解)|口播对口型|对口型念词|边走边开口说)",
            positive_body,
        )
        if bad_mouth:
            errors.append(f"画外音模式下严禁触发人物开口口型词「{bad_mouth.group(0)}」")

    if plain_locked:
        bad_logo = re.search(
            r"(?:推近(?:展示)?(?:胸口|左胸|袖口|前胸)?(?:白色?小标|刺绣小?标|刺绣Logo|字母Logo|徽章|品牌标|大印花)|"
            r"特写(?:胸口|左胸)(?:刺绣|Logo|字母|小标))",
            positive_body,
            re.IGNORECASE,
        )
        if bad_logo:
            errors.append(f"纯素面商品（plain_surface_locked=true）严禁出现虚构标识特写「{bad_logo.group(0)}」")

    if "严禁" not in prompt or "字幕" not in prompt:
        errors.append("缺少禁内生画面字幕约束")

    if require_full:
        if not any(k in prompt for k in ("18%", "安全区", "底边")):
            errors.append("缺少 9:16 底部小黄车安全区（18%～76%）构图约束")
        if not any(k in prompt for k in ("闭唇", "严禁张嘴", "不张嘴")):
            errors.append("缺少闭唇静默防张嘴口型硬锁")

    return {
        "status": "PASS" if not errors else "FAIL",
        "passed": len(errors) == 0,
        "errors": errors,
    }


def run_self_test() -> int:
    # 1. 上装全槽位差异化 + 缺背 + 素面锁 + check_timeline
    out1 = orchestrate({
        "sku_fact_anchor": {"sku_id": "SELF-01", "sku_name": "户外防风冲锋衣带帽子可拆 黑色 XL", "cat_l3": "冲锋衣裤"},
        "multiview_meta": {"has_back": False, "has_visible_logo": False, "logo_fact": "纯素面无外露印花与胸标"},
        "slot_index": 1,
        "month": 7,
    })
    assert out1["body_zone"] == "upper_body", out1["body_zone"]
    assert "纯素面零标硬锁" in out1["stage1_keyframe_plan"]["prompt"]
    assert "冬季" not in out1["selected_env"]["title"]
    chk1 = check_timeline({"magi2_timeline_prompt": out1["magi2_timeline_prompt"], "multiview_meta": {"has_back": False, "has_visible_logo": False, "logo_fact": "纯素面"}, "audio_mode": "voiceover"})
    assert chk1["passed"], chk1

    # 2. 非户外器物（美妆面霜带文字）
    out2 = orchestrate({
        "sku_fact_anchor": {"sku_id": "SELF-02", "sku_name": "B5保湿修护面霜 50ml", "cat_l1": "美妆护肤", "cat_l3": "面霜"},
        "multiview_meta": {"has_back": True, "has_visible_logo": True, "logo_fact": "商品文字：正面印有『B5 修护保湿霜 50ml』"},
        "slot_index": 2,
    })
    assert out2["body_zone"] == "object", out2["body_zone"]
    assert "B5 修护保湿霜 50ml" in out2["stage1_keyframe_plan"]["prompt"]

    # 3. 拦截露背/开口/素面造标
    bad_chk = check_timeline({
        "magi2_timeline_prompt": "[0.0s-3.5s] 转身露出后背大印花 [3.5s-10.0s] 推近胸口白色小标且面对镜头开口介绍 [10.0s-15.0s] 结束 严禁字幕",
        "multiview_meta": {"has_back": False, "plain_surface_locked": True},
        "audio_mode": "voiceover",
    })
    assert not bad_chk["passed"] and len(bad_chk["errors"]) >= 3, bad_chk

    print(json.dumps({"selfTest": "passed", "version": VERSION, "cases": 3}, ensure_ascii=False))
    return 0


def main() -> None:
    parser = argparse.ArgumentParser(description="京东种草视频 Prompt 编排引擎 (v1.1.0)")
    parser.add_argument("--self-test", action="store_true", help="运行内置核心规则与防穿帮自检")
    sub = parser.add_subparsers(dest="cmd", required=False)

    p_orch = sub.add_parser("orchestrate")
    p_orch.add_argument("--json-stdin", action="store_true")
    p_orch.add_argument("--json-file", default=None)

    p_chk = sub.add_parser("check-timeline")
    p_chk.add_argument("--json-stdin", action="store_true")
    p_chk.add_argument("--json-file", default=None)

    args = parser.parse_args()
    if args.self_test:
        sys.exit(run_self_test())
    if not args.cmd:
        parser.print_help()
        sys.exit(2)

    if getattr(args, "json_file", None):
        raw = Path(args.json_file).expanduser().resolve().read_text(encoding="utf-8")
    else:
        raw = sys.stdin.read()

    try:
        payload = json.loads(raw) if raw.strip() else {}
    except Exception as exc:
        print(json.dumps({"status": "FAIL", "errors": [f"JSON 解析失败: {exc}"]}, ensure_ascii=False))
        sys.exit(2)

    if args.cmd == "orchestrate":
        res = orchestrate(payload)
        print(json.dumps(res, ensure_ascii=False, indent=2))
        sys.exit(0)
    else:
        res = check_timeline(payload)
        print(json.dumps(res, ensure_ascii=False, indent=2))
        sys.exit(0 if res["passed"] else 2)


if __name__ == "__main__":
    main()
