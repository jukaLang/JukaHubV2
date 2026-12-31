package main

// vkime.go — input methods for the on-screen keyboard's Japanese and Chinese
// layouts.
//
// Japanese (layout "ja") takes romaji and composes kana as it is typed. Chinese
// (layout "zh") takes pinyin and offers Hanzi candidates. The composition is
// not written into the field until it is committed (Space, Enter, or a strip
// cell). The field draws the pre-edit at the caret in the accent colour with an
// underline, and the suggestion strip shows the candidates.
//
// This file has no SDL calls: the tables and rules are tested on their own
// (vkime_test.go). The physical keyboard's pre-edit card lives in vkpreedit.go.

import (
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/veandco/go-sdl2/ttf"
)

type vkComposeMode uint8

const (
	vkComposeNone vkComposeMode = iota
	vkComposeKana
	vkComposePinyin
)

// vkComposeModeFor maps a layout's Compose field to its engine.
func vkComposeModeFor(l *vkLayout) vkComposeMode {
	if l == nil {
		return vkComposeNone
	}
	switch strings.ToLower(strings.TrimSpace(l.Compose)) {
	case "kana":
		return vkComposeKana
	case "pinyin":
		return vkComposePinyin
	}
	return vkComposeNone
}

const (
	// vkIMEMaxRaw bounds the letters held before a commit.
	vkIMEMaxRaw = 48
	// vkIMEMaxCands is how many candidates the strip shows.
	vkIMEMaxCands = 3
)

// vkIMECand is one strip choice: the text it commits, and whether choosing it
// clears the whole raw input (a literal fallback or a whole phrase) instead of
// only the syllable it covers, leaving the trailing letters pending.
type vkIMECand struct {
	text  string
	clear bool
}

type vkIMEStore struct {
	raw     string // typed romaji or pinyin letters (lower case)
	pending string // letters not covered by the candidates yet
	preedit string // kana pre-edit (hiragana plus pending letters)
	cands   []vkIMECand
}

var vkIME vkIMEStore

// ── Kana ─────────────────────────────────────────────────────────────────

// vkKanaTable is the romaji-to-hiragana table. The converter tries the
// longest key first, so "sha" wins over "sa" and "kya" over "ka".
var vkKanaTable = map[string]string{
	"a": "あ", "i": "い", "u": "う", "e": "え", "o": "お",
	"ka": "か", "ki": "き", "ku": "く", "ke": "け", "ko": "こ",
	"sa": "さ", "shi": "し", "su": "す", "se": "せ", "so": "そ",
	"ta": "た", "chi": "ち", "tsu": "つ", "te": "て", "to": "と",
	"na": "な", "ni": "に", "nu": "ぬ", "ne": "ね", "no": "の",
	"ha": "は", "hi": "ひ", "fu": "ふ", "he": "へ", "ho": "ほ",
	"ma": "ま", "mi": "み", "mu": "む", "me": "め", "mo": "も",
	"ya": "や", "yu": "ゆ", "yo": "よ",
	"ra": "ら", "ri": "り", "ru": "る", "re": "れ", "ro": "ろ",
	"wa": "わ", "wo": "を", "n": "ん",
	"si": "し", "ti": "ち", "tu": "つ", "hu": "ふ", "zi": "じ",
	"ga": "が", "gi": "ぎ", "gu": "ぐ", "ge": "げ", "go": "ご",
	"za": "ざ", "ji": "じ", "zu": "ず", "ze": "ぜ", "zo": "ぞ",
	"da": "だ", "di": "ぢ", "du": "づ", "de": "で", "do": "ど",
	"ba": "ば", "bi": "び", "bu": "ぶ", "be": "べ", "bo": "ぼ",
	"pa": "ぱ", "pi": "ぴ", "pu": "ぷ", "pe": "ぺ", "po": "ぽ",
	"va": "ゔぁ", "vi": "ゔぃ", "vu": "ゔ", "ve": "ゔぇ", "vo": "ゔぉ",
	"kya": "きゃ", "kyu": "きゅ", "kyo": "きょ",
	"sha": "しゃ", "shu": "しゅ", "sho": "しょ",
	"sya": "しゃ", "syu": "しゅ", "syo": "しょ",
	"cha": "ちゃ", "chu": "ちゅ", "cho": "ちょ",
	"tya": "ちゃ", "tyu": "ちゅ", "tyo": "ちょ",
	"nya": "にゃ", "nyu": "にゅ", "nyo": "にょ",
	"hya": "ひゃ", "hyu": "ひゅ", "hyo": "ひょ",
	"mya": "みゃ", "myu": "みゅ", "myo": "みょ",
	"rya": "りゃ", "ryu": "りゅ", "ryo": "りょ",
	"gya": "ぎゃ", "gyu": "ぎゅ", "gyo": "ぎょ",
	"ja": "じゃ", "ju": "じゅ", "jo": "じょ",
	"jya": "じゃ", "jyu": "じゅ", "jyo": "じょ",
	"zya": "じゃ", "zyu": "じゅ", "zyo": "じょ",
	"bya": "びゃ", "byu": "びゅ", "byo": "びょ",
	"pya": "ぴゃ", "pyu": "ぴゅ", "pyo": "ぴょ",
	"fa": "ふぁ", "fi": "ふぃ", "fe": "ふぇ", "fo": "ふぉ",
	"wi": "うぃ", "we": "うぇ",
	"tsa": "つぁ", "tsi": "つぃ", "tse": "つぇ", "tso": "つぉ",
	"xa": "ぁ", "xi": "ぃ", "xu": "ぅ", "xe": "ぇ", "xo": "ぉ",
	"xya": "ゃ", "xyu": "ゅ", "xyo": "ょ", "xtu": "っ", "xwa": "ゎ",
	"la": "ぁ", "li": "ぃ", "lu": "ぅ", "le": "ぇ", "lo": "ぉ",
	"lya": "ゃ", "lyu": "ゅ", "lyo": "ょ", "ltu": "っ", "lwa": "ゎ",
}

func vkKanaVowel(b byte) bool {
	return b == 'a' || b == 'i' || b == 'u' || b == 'e' || b == 'o'
}

func vkKanaConsonant(b byte) bool {
	return b >= 'a' && b <= 'z' && !vkKanaVowel(b) && b != 'n'
}

// vkKanaConvert turns the leading complete syllables of raw into hiragana and
// returns the letters left over (an unfinished syllable). Rules:
//   - a doubled consonant (not n) is the small tsu: "gakkou" -> がっこう
//   - n before a consonant or at the end is ん: "kan" -> かん
//   - '-' is the long vowel mark ー
//   - the longest table key wins: "kya" -> きゃ, "sha" -> しゃ
func vkKanaConvert(raw string) (string, string) {
	var b strings.Builder
	for i := 0; i < len(raw); {
		rest := raw[i:]
		if rest[0] == '-' {
			b.WriteString("ー")
			i++
			continue
		}
		// "tch" is the small tsu before ちゃ: "matcha" -> まっちゃ.
		if strings.HasPrefix(rest, "tch") {
			b.WriteString("っ")
			i++
			continue
		}
		if len(rest) >= 2 && rest[0] == rest[1] && vkKanaConsonant(rest[0]) {
			b.WriteString("っ")
			i++
			continue
		}
		if rest[0] == 'n' {
			if len(rest) == 1 {
				b.WriteString("ん")
				i++
				continue
			}
			nxt := rest[1]
			if nxt == 'n' {
				b.WriteString("ん")
				i++
				continue
			}
			if nxt == 'y' {
				if len(rest) == 2 {
					// "ny" may still become にゃ: hold it back.
					return b.String(), rest
				}
			} else if !vkKanaVowel(nxt) {
				b.WriteString("ん")
				i++
				continue
			}
		}
		max := len(rest)
		if max > 4 {
			max = 4
		}
		matched := false
		for l := max; l >= 1; l-- {
			if v, ok := vkKanaTable[rest[:l]]; ok {
				b.WriteString(v)
				i += l
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		// The rest is not a complete syllable: keep it as pending letters.
		return b.String(), rest
	}
	return b.String(), ""
}

// vkKataFromHira maps hiragana runes to their katakana forms; anything else is
// left as it is (so the long vowel mark ー survives).
func vkKataFromHira(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 0x3041 && r <= 0x3096 {
			return r + 0x60
		}
		return r
	}, s)
}

func vkKanaStateFor(raw string) (cands []vkIMECand, pending, preedit string) {
	hira, rest := vkKanaConvert(raw)
	if hira == "" {
		return []vkIMECand{{text: raw, clear: true}}, "", raw
	}
	add := func(text string, clear bool) {
		for _, c := range cands {
			if c.text == text {
				return
			}
		}
		cands = append(cands, vkIMECand{text: text, clear: clear})
	}
	add(hira, false)
	kata := vkKataFromHira(hira)
	add(kata, false)
	add(raw, true)
	if len(cands) > vkIMEMaxCands {
		cands = cands[:vkIMEMaxCands]
	}
	return cands, rest, hira + rest
}

// ── Pinyin ───────────────────────────────────────────────────────────────

// vkPinyinData lists the pinyin syllables the engine knows, each with the
// Hanzi offered for it, the most common character first. A syllable's first
// character is also the default pick for that syllable inside a longer word.
// The format is one "syllable: characters" line per syllable.
var vkPinyinData = `
a: 啊 阿 呵
ai: 爱 哎 艾 矮 挨 唉
an: 安 按 案 暗 岸 俺
ang: 昂
ao: 奥 傲 熬 凹 袄 澳
ba: 把 吧 八 爸 拔 霸 罢 巴
bai: 白 百 摆 败 拜 柏 伯
ban: 办 半 班 板 般 搬 版 伴 扮 拌
bang: 帮 棒 绑 榜 邦 傍 磅
bao: 包 报 保 宝 抱 暴 爆 薄 饱 堡 剥
bei: 被 北 备 背 杯 悲 倍 贝 辈 碑
ben: 本 笨 奔
beng: 崩 蹦 泵 绷
bi: 比 必 笔 毕 闭 逼 鼻 币 弊 避 壁 臂 碧
bian: 变 边 便 遍 编 辩 辨 鞭 贬
biao: 表 标 彪 镖
bie: 别 憋 瘪
bin: 宾 滨 彬 斌 濒
bing: 并 病 兵 冰 饼 屏 丙 柄
bo: 波 博 播 拨 剥 伯 薄 脖 搏 驳 泊 玻
bu: 不 部 步 布 补 捕 卜 哺
ca: 擦
cai: 才 菜 彩 财 猜 采 裁 踩
can: 参 餐 残 灿 惨 蚕
cang: 藏 仓 苍 舱
cao: 草 操 曹 槽 糙
ce: 测 策 侧 册 厕
ceng: 曾 层 蹭
cha: 查 茶 差 插 叉 察 岔
chai: 拆 柴 差
chan: 产 缠 馋 颤 铲 禅 蝉
chang: 常 长 场 唱 厂 尝 肠 偿 昌 畅
chao: 超 朝 吵 炒 抄 潮 巢
che: 车 扯 撤 彻
chen: 陈 晨 沉 尘 臣 趁 衬 称
cheng: 成 程 城 称 乘 承 诚 撑 橙 秤 呈
chi: 吃 持 迟 池 尺 翅 赤 齿 耻
chong: 冲 重 虫 宠 充 崇
chou: 抽 愁 丑 臭 仇 筹 稠
chu: 出 处 除 初 楚 厨 触 储 畜 础
chuan: 传 穿 船 川 串 喘
chuang: 床 窗 创 闯 疮
chui: 吹 锤 垂 炊
chun: 春 纯 唇 蠢 醇
ci: 次 此 词 刺 磁 瓷 慈 辞 赐
cong: 从 聪 葱 匆 丛
cou: 凑
cu: 粗 促 醋 簇
cui: 催 脆 翠 摧 崔 粹
cun: 存 村 寸
cuo: 错 措 搓 挫 撮
da: 大 打 达 答 搭
dai: 代 带 待 戴 袋 呆 贷 逮
dan: 但 单 蛋 担 淡 弹 旦 胆 丹
dang: 当 党 挡 档 荡 铛
dao: 到 道 导 刀 倒 岛 盗 稻 蹈
de: 的 得 德 地
dei: 得
deng: 等 灯 登 邓 凳 瞪
di: 第 地 低 弟 底 帝 递 敌 滴 笛 抵
dian: 点 电 店 典 殿 垫 惦
diao: 调 掉 吊 钓 雕 叼
die: 跌 叠 蝶 碟 谍 爹
ding: 定 订 顶 丁 盯 钉 鼎
diu: 丢
dong: 动 东 懂 冬 洞 冻 董 栋
dou: 都 斗 豆 逗 抖 陡 兜
du: 度 都 读 独 毒 堵 肚 渡 杜 督 赌
duan: 段 断 短 端 锻
dui: 对 队 堆 兑
dun: 顿 蹲 盾 吨 炖 钝
duo: 多 朵 躲 夺 跺 舵 惰 堕
e: 额 饿 恶 俄 鹅
en: 嗯 恩
er: 二 而 儿 耳 尔
fa: 发 法 罚 乏 伐 阀
fan: 饭 反 翻 烦 范 犯 返 凡 繁 帆
fang: 方 放 房 访 防 仿 芳 妨
fei: 非 飞 费 肥 废 肺 匪
fen: 分 份 粉 芬 奋 愤 纷 坟 粪
feng: 风 封 丰 峰 疯 缝 凤 锋 蜂 逢
fo: 佛
fou: 否
fu: 服 福 复 富 父 付 夫 负 副 附 妇 扶 浮 符 幅 腐 辅 府 抚
ga: 嘎 咖 尬
gai: 该 改 盖 概 钙
gan: 感 干 敢 赶 肝 甘 杆 尴
gang: 刚 钢 港 岗 缸 纲
gao: 高 告 搞 稿 糕 膏
ge: 个 各 格 哥 歌 割 阁 隔 胳 鸽
gei: 给
gen: 根 跟
geng: 更 耕 梗 耿 羹
gong: 工 公 共 功 供 宫 攻 恭 贡 弓 巩
gou: 够 狗 购 沟 构 勾 钩
gu: 古 故 顾 谷 股 鼓 固 姑 孤 估 骨
gua: 挂 瓜 刮 寡 卦
guai: 怪 乖 拐
guan: 关 管 观 馆 官 冠 惯 灌 罐 贯
guang: 光 广 逛
gui: 规 贵 归 鬼 柜 跪 轨 桂 硅 龟
gun: 滚 棍
guo: 国 过 果 锅 郭 裹
ha: 哈
hai: 还 海 害 孩 嗨
han: 汉 喊 含 寒 汗 韩 罕 撼 焊 旱
hang: 行 航 杭 巷
hao: 好 号 毫 豪 耗 浩 郝 壕
he: 和 合 何 河 喝 贺 核 盒 荷 呵 鹤 赫
hei: 黑 嘿
hen: 很 恨 狠 痕
heng: 横 恒 衡 哼
hong: 红 洪 宏 轰 哄 虹 鸿 烘
hou: 后 候 厚 猴 喉 吼 侯
hu: 互 湖 户 护 乎 呼 忽 壶 虎 胡 糊 蝴 狐 沪
hua: 话 化 花 华 画 划 滑 哗
huai: 坏 怀 淮 槐
huan: 欢 换 环 唤 患 缓 焕 幻
huang: 黄 慌 皇 荒 晃 煌 凰 谎
hui: 会 回 汇 惠 挥 灰 辉 毁 悔 慧 绘 贿 徽
hun: 混 婚 昏 魂 浑
huo: 或 活 火 货 伙 获 祸 惑 霍
ji: 几 机 及 己 计 记 集 级 极 急 鸡 积 基 际 技 季 寄 挤 纪 继 击 迹 激 吉 籍 辑 饥 脊
jia: 家 加 价 假 架 佳 甲 夹 嘉 嫁 驾
jian: 见 间 件 建 简 减 检 键 健 兼 尖 艰 肩 监 剑 渐 箭 荐 鉴 践 溅
jiang: 将 讲 江 奖 降 酱 匠 疆 姜 桨 僵
jiao: 教 叫 交 觉 较 脚 角 饺 胶 焦 骄 娇 郊 浇 矫 搅 轿 酵 蕉
jie: 解 结 接 节 姐 街 借 介 界 届 戒 杰 洁 捷 截 揭 皆 阶 劫 竭
jin: 进 金 今 近 尽 紧 仅 禁 劲 浸 锦 谨 津 筋 斤 晋
jing: 经 精 京 静 景 睛 境 警 竞 竟 镜 敬 净 径 惊 晶 井 颈
jiong: 窘 炯
jiu: 就 九 久 酒 究 旧 救 纠 揪 舅 疚
ju: 据 句 局 举 具 居 剧 巨 拒 距 聚 俱 惧 矩 菊 橘
juan: 卷 捐 娟 倦 眷 圈 鹃
jue: 决 觉 绝 掘 爵 倔 诀
jun: 军 均 君 俊 峻 骏 菌 钧 郡
ka: 卡 咖 喀
kai: 开 凯 慨 楷
kan: 看 砍 刊 堪 勘 坎 侃
kang: 抗 康 扛 炕 慷 糠
kao: 靠 考 烤 拷 铐
ke: 可 科 课 克 客 刻 颗 壳 渴 咳 棵 磕 柯
ken: 肯 啃 垦 恳
keng: 坑 吭
kong: 空 控 恐 孔
kou: 口 扣 抠 寇 叩
ku: 哭 苦 库 酷 裤 枯 窟
kua: 夸 跨 垮 挎
kuai: 快 块 筷 会
kuan: 款 宽
kuang: 况 矿 狂 框 眶 筐 旷
kui: 亏 愧 溃 窥 葵 魁 馈
kun: 困 捆 昆 坤
kuo: 括 阔 扩 廓
la: 拉 啦 辣 蜡 腊 喇 垃 落
lai: 来 赖 莱
lan: 蓝 兰 栏 烂 懒 览 篮 拦 缆 揽 滥 澜
lang: 浪 朗 郎 狼 廊 琅
lao: 老 劳 牢 捞 涝 烙 姥 酪
le: 了 乐 勒 肋
lei: 类 累 雷 泪 蕾 磊 擂
leng: 冷 愣 棱
li: 里 理 力 利 立 离 李 礼 例 历 励 丽 厉 梨 黎 璃 莉 粒 沥 隶 栗 狸 犁 鲤
lia: 俩
lian: 连 联 脸 练 恋 莲 廉 怜 炼 链 帘 敛 镰
liang: 两 量 亮 凉 良 梁 粮 辆 谅 晾
liao: 了 料 聊 疗 辽 寥 撩 缭
lie: 列 烈 裂 猎 劣 咧
lin: 林 临 邻 淋 琳 磷 鳞 凛 吝 赁
ling: 领 零 令 灵 龄 铃 岭 凌 陵 伶 玲 菱 羚
liu: 六 流 留 刘 柳 溜 榴 硫 瘤 浏 遛
long: 龙 弄 隆 笼 聋 拢 垄
lou: 楼 漏 露 搂 陋 篓 娄
lu: 路 录 露 陆 鹿 炉 卢 芦 鲁 卤 虏 麓 碌 禄 颅 庐
luan: 乱 卵 峦
lue: 略 掠
lve: 略 掠
lun: 论 轮 伦 沦 仑 抡
luo: 落 罗 络 洛 骆 锣 萝 逻 螺 裸 骡 箩
lv: 绿 旅 律 虑 率 铝 履 屡 缕 滤 侣 驴 吕 氯
ma: 吗 妈 马 麻 骂 码 玛 蚂 嘛 抹
mai: 买 卖 迈 麦 埋 脉 霾
man: 满 慢 曼 漫 蛮 馒 瞒 蔓
mang: 忙 盲 茫 芒 莽 蟒
mao: 毛 猫 帽 冒 貌 贸 矛 茅 锚 茂 卯
me: 么
mei: 没 每 美 妹 媒 煤 梅 眉 霉 枚 玫 酶 魅 媚 镁
men: 们 门 闷 焖
meng: 梦 蒙 猛 盟 萌 孟 锰 朦 檬
mi: 米 密 迷 秘 蜜 谜 眯 弥 觅 泌 幂
mian: 面 棉 免 眠 绵 勉 缅
miao: 秒 苗 妙 描 庙 瞄 渺 喵
mie: 灭 蔑 咩
min: 民 敏 闽 皿 泯 悯 抿
ming: 明 名 命 鸣 铭 冥 茗
miu: 谬
mo: 摸 模 磨 魔 末 莫 墨 默 沫 漠 陌 寞 膜 摩 抹 茉 蘑 馍
mou: 某 谋 眸 牟
mu: 目 木 母 亩 模 幕 墓 慕 暮 牧 穆 拇 姆 牡
na: 那 拿 哪 纳 呐 钠 娜
nai: 奶 耐 奈 乃 氖
nan: 难 男 南 楠 喃
nang: 囊
nao: 脑 闹 恼 挠 瑙
ne: 呢
nei: 内 那 馁
nen: 嫩
neng: 能
ni: 你 尼 泥 呢 拟 逆 腻 匿 妮 霓 倪 溺 昵
nian: 年 念 粘 黏 碾 撵 捻 廿
niang: 娘 酿
niao: 鸟 尿 溺 袅
nie: 捏 聂 孽 涅 镍 啮 镊
nin: 您
ning: 宁 凝 拧 柠 咛 狞 泞
niu: 牛 扭 纽 钮 妞 拗
nong: 农 弄 浓 脓
nu: 努 怒 奴 弩
nuan: 暖
nue: 虐 疟
nve: 虐 疟
nuo: 诺 挪 懦 糯
nv: 女
o: 哦 噢
ou: 欧 偶 呕 鸥 殴 藕
pa: 怕 爬 趴 帕 啪 琶
pai: 拍 排 牌 派 徘 湃
pan: 盘 判 盼 攀 潘 畔 叛 磐
pang: 旁 胖 庞 螃 彷
pao: 跑 泡 抛 炮 袍 刨 咆
pei: 配 陪 赔 培 佩 沛 裴 胚
pen: 喷 盆
peng: 朋 碰 鹏 彭 棚 蓬 膨 烹 捧 砰 澎 篷
pi: 批 皮 匹 屁 披 劈 疲 脾 啤 僻 譬 坯 琵 毗 痞
pian: 片 篇 骗 偏 便 翩
piao: 票 飘 漂 瓢 瞟
pie: 撇 瞥
pin: 品 拼 频 贫 聘
ping: 平 评 苹 凭 瓶 屏 乒 坪 萍
po: 破 坡 婆 迫 颇 泼 魄 珀 泊
pu: 普 铺 扑 仆 朴 浦 谱 曝 瀑 圃 蒲 脯 璞
qi: 起 其 气 期 七 器 奇 齐 骑 棋 旗 企 弃 妻 欺 漆 戚 凄 祈 栖 歧 泣 契 砌
qia: 恰 卡 掐 洽
qian: 前 千 钱 签 浅 欠 牵 迁 谦 铅 嵌 歉 潜 遣 谴 纤 乾 黔 虔
qiang: 强 墙 抢 枪 腔 呛 羌 蔷
qiao: 桥 巧 敲 瞧 悄 乔 侨 翘 鞘 峭 俏 撬 锹 樵 憔
qie: 且 切 怯 窃 茄 惬 妾
qin: 亲 勤 琴 侵 秦 芹 禽 寝 沁 擒 钦
qing: 请 情 清 青 轻 晴 庆 倾 顷 氢 卿 擎 蜻
qiong: 穷 琼 穹
qiu: 求 球 秋 丘 邱 囚 酋 泅 蚯 裘
qu: 去 取 区 曲 趣 躯 驱 屈 渠 娶 趋 蛆 觑 祛
quan: 全 权 劝 圈 泉 拳 犬 券 痊 诠
que: 却 确 缺 雀 鹊 瘸 阙 炔
qun: 群 裙
ran: 然 染 燃 冉
rang: 让 嚷 壤 攘 瓤
rao: 绕 扰 饶 娆
re: 热 惹
ren: 人 任 认 仁 忍 刃 韧 妊 纫 饪
reng: 扔 仍
ri: 日
rong: 容 荣 融 溶 熔 绒 蓉 茸 榕 冗 戎
rou: 肉 柔 揉 蹂 糅
ru: 入 如 儒 乳 辱 汝 茹 蠕 孺 褥
ruan: 软 阮
rui: 瑞 锐 蕊 睿
run: 润 闰
ruo: 若 弱 偌
sa: 撒 洒 萨 仨 飒
sai: 赛 塞 腮 鳃
san: 三 散 伞 叁
sang: 桑 丧 嗓
sao: 扫 嫂 骚 搔 臊
se: 色 涩 瑟 塞 啬
sen: 森
seng: 僧
sha: 杀 沙 傻 啥 纱 刹 砂 煞 鲨 厦
shai: 晒 筛
shan: 山 闪 扇 善 衫 珊 删 煽 擅 膳 汕 陕 赡
shang: 上 商 伤 赏 尚 裳 晌
shao: 少 烧 绍 稍 哨 梢 勺 韶 邵 捎 芍
she: 社 设 舍 射 蛇 舌 涉 摄 奢 赦 慑
shei: 谁
shen: 身 深 神 什 甚 申 伸 审 婶 肾 慎 渗 参 绅 呻
sheng: 生 声 省 胜 升 剩 圣 盛 绳 牲 甥 笙
shi: 是 时 十 事 使 实 市 世 师 石 食 识 失 始 式 示 视 试 诗 史 士 室 势 适 施 湿 释 饰 狮 氏 誓 逝 仕 柿 拭 嗜 矢 尸 屎
shou: 手 收 受 首 瘦 兽 售 授 守 寿 狩
shu: 书 数 树 属 熟 输 术 述 束 蔬 梳 舒 疏 鼠 蜀 薯 曙 淑 赎 竖 墅 恕
shua: 刷 耍
shuai: 帅 摔 甩 衰 蟀
shuan: 栓 拴 涮 闩
shuang: 双 爽 霜
shui: 水 谁 睡 税
shun: 顺 瞬 吮 舜
shuo: 说 硕 朔 烁
si: 四 思 斯 死 司 似 私 丝 撕 寺 饲 肆 嘶 嗣 祀 伺 巳
song: 送 松 宋 颂 耸 怂 讼 诵 嵩
sou: 搜 艘 嗖
su: 素 速 苏 诉 宿 俗 塑 肃 粟 酥 溯
suan: 算 酸 蒜
sui: 虽 随 岁 碎 穗 遂 髓 隋 隧 祟
sun: 损 孙 笋 榫 隼
suo: 所 缩 锁 索 嗦 唆 蓑 琐 娑
ta: 他 她 它 塔 踏 塌 榻 沓 挞 蹋
tai: 太 台 态 抬 胎 泰 汰 苔 钛 肽
tan: 谈 弹 叹 探 摊 滩 贪 坦 碳 炭 潭 痰 毯 檀 谭 瘫 昙
tang: 堂 糖 汤 躺 烫 趟 唐 塘 膛 螳 棠 搪 倘
tao: 套 逃 桃 淘 讨 陶 涛 掏 滔 萄 绦
te: 特 忑 忒
teng: 疼 腾 藤 誊 滕
ti: 提 体 题 替 踢 梯 剃 剔 惕 涕 蹄 啼 屉
tian: 天 田 甜 填 添 舔 恬 腆
tiao: 条 跳 挑 调 迢 眺 窕 佻
tie: 铁 贴 帖 餮
ting: 听 停 庭 厅 挺 艇 廷 亭 婷 霆 蜓 汀
tong: 同 通 统 痛 铜 桶 筒 童 桐 瞳 捅 酮 彤
tou: 头 投 透 偷 骰
tu: 图 土 突 途 涂 徒 吐 兔 秃 屠 凸 荼
tuan: 团
tui: 推 退 腿 褪 颓 蜕
tun: 吞 屯 臀 囤 豚 饨
tuo: 脱 拖 托 妥 拓 驼 陀 唾 椭 驮 鸵
wa: 挖 瓦 哇 蛙 娃 袜 洼
wai: 外 歪 崴
wan: 完 万 晚 玩 碗 弯 湾 丸 顽 挽 婉 惋 腕 宛 烷
wang: 网 王 往 望 忘 旺 汪 枉 妄 亡 惘
wei: 为 位 未 味 维 委 围 伟 威 卫 喂 胃 谓 慰 违 尾 唯 微 危 伪 纬 萎 畏 巍 偎
wen: 问 文 闻 温 稳 吻 纹 蚊 瘟 紊 汶
weng: 翁 嗡 瓮
wo: 我 握 窝 卧 沃 蜗 涡 挝 倭 喔
wu: 无 五 物 务 屋 舞 午 武 误 雾 悟 污 乌 吴 吾 伍 侮 捂 梧 晤 坞 巫 诬 毋 戊 兀
xi: 西 系 息 习 喜 希 吸 洗 细 戏 席 稀 溪 惜 锡 熄 嘻 夕 昔 析 悉 膝 曦 汐 媳 铣
xia: 下 吓 夏 瞎 虾 峡 侠 狭 霞 辖 暇 瑕 匣
xian: 先 现 线 限 显 险 鲜 献 县 闲 贤 仙 掀 衔 嫌 弦 舷 腺 馅 羡 宪 陷 纤 冼
xiang: 想 向 相 象 香 乡 响 项 像 箱 详 祥 享 巷 橡 湘 翔 厢 镶 饷
xiao: 小 笑 校 消 晓 效 销 孝 萧 肖 潇 霄 硝 逍 嚣 箫 淆 哮 枭
xie: 些 写 谢 鞋 协 斜 携 泄 卸 屑 械 胁 邪 歇 蝎 挟 偕 谐 亵 榭 邂 蟹
xin: 新 心 信 欣 辛 薪 锌 芯 馨 鑫 衅 忻
xing: 行 性 星 姓 兴 形 醒 幸 杏 刑 型 腥 猩 邢 惺
xiong: 兄 胸 凶 雄 熊 汹 匈
xiu: 修 休 秀 绣 袖 锈 嗅 羞 朽 宿
xu: 需 许 续 须 序 虚 徐 绪 蓄 叙 畜 嘘 墟 絮 婿 胥 戌 吁 煦 诩
xuan: 宣 选 悬 旋 玄 喧 轩 炫 绚 渲 楦 眩 铉 癣
xue: 学 雪 血 穴 削 靴 薛 谑 鳕 噱
xun: 寻 训 迅 讯 巡 旬 循 逊 熏 勋 殉 汛 驯 荀 巽 埙
ya: 呀 压 牙 亚 鸭 雅 押 芽 哑 崖 涯 娅 蚜
yan: 眼 言 演 研 严 验 烟 沿 盐 燕 延 颜 厌 宴 艳 焰 淹 掩 咽 岩 炎 阎 彦 谚 堰 砚 焉 腌 蜒 筵 奄
yang: 样 阳 养 洋 羊 央 扬 杨 仰 氧 痒 秧 鸯 佯 漾 恙 徉
yao: 要 药 咬 遥 摇 腰 妖 邀 耀 姚 尧 钥 吆 舀 窈 谣 徭
ye: 也 夜 业 叶 页 爷 野 液 冶 椰 噎 掖 腋 谒
yi: 一 以 已 意 义 易 医 衣 亿 议 艺 仪 移 疑 遗 依 伊 宜 益 译 异 翼 亦 忆 抑 役 疫 毅 溢 逸 谊 姨 椅 蚁 倚 矣 邑 屹 弈 奕 羿 驿 绎 臆 熠 铱 咦
yin: 因 音 印 引 银 阴 饮 隐 姻 吟 淫 瘾 尹 荫 寅 蚓 殷 铟 喑
ying: 应 英 影 硬 赢 营 迎 映 盈 蝇 婴 樱 鹰 荧 莹 萤 颖 缨 膺 莺 鹦 瀛
yo: 哟 唷
yong: 用 永 拥 勇 涌 泳 庸 佣 咏 甬 蛹 俑 臃 邕 痈
you: 有 又 由 友 游 右 优 油 邮 尤 犹 忧 悠 诱 佑 幽 幼 釉 柚 鱿 黝 囿 宥 蚴 铀
yu: 与 于 语 雨 鱼 遇 预 玉 余 育 域 愈 欲 渔 娱 愚 寓 宇 羽 狱 誉 浴 郁 喻 御 豫 逾 渝 俞 榆 予 屿 禹 迂 淤 妤 毓 腴 谕 峪 芋 煜 钰 禺
yuan: 原 元 远 院 愿 园 员 圆 源 缘 冤 渊 援 猿 垣 袁 怨 鸳 辕 媛 鸢 沅 苑 塬 掾
yue: 月 乐 越 约 阅 跃 岳 悦 粤 钥 曰 钺 栎 樾
yun: 运 云 晕 允 匀 韵 孕 蕴 耘 芸 纭 陨 郧 恽 愠 氲
za: 杂 砸 咋 扎 匝 咂
zai: 在 再 载 灾 栽 宰 崽 哉 仔
zan: 赞 咱 暂 攒 簪 昝 錾
zang: 藏 脏 葬 赃 臧
zao: 早 造 遭 糟 灶 燥 躁 澡 枣 蚤 凿 藻 皂
ze: 则 责 泽 择 仄 啧 帻
zei: 贼
zen: 怎
zeng: 增 曾 赠 憎 综 缯 锃 甑
zha: 炸 扎 渣 闸 眨 榨 乍 诈 喳 札 铡 咤 蚱 栅 楂
zhai: 摘 窄 债 宅 寨 斋 择 翟
zhan: 站 战 展 占 粘 沾 盏 斩 崭 栈 绽 湛 瞻 毡 詹 辗 颤 蘸
zhang: 张 长 章 掌 涨 账 丈 帐 障 胀 仗 杖 樟 彰 蟑 瘴 漳 璋 獐
zhao: 找 照 招 朝 召 罩 兆 赵 昭 沼 爪 肇 钊
zhe: 这 着 者 折 哲 浙 遮 辙 蔗 蜇 鹧 褶
zhen: 真 镇 针 阵 震 珍 诊 振 枕 疹 斟 帧 侦 贞 甄 砧 榛 臻 箴 圳 缜 祯 赈
zheng: 正 整 政 证 争 挣 征 蒸 睁 筝 症 郑 怔 铮 狰 拯 帧 诤
zhi: 只 之 知 直 指 纸 支 至 制 治 志 致 质 止 值 执 职 植 置 智 织 汁 芝 枝 肢 脂 蜘 侄 址 旨 滞 窒 帜 秩 稚 炙 痔 峙 挚 掷 栉 桎 帙 咫 祉
zhong: 中 种 重 众 终 钟 忠 肿 仲 衷 踵 盅 冢
zhou: 周 州 洲 舟 轴 皱 骤 昼 宙 咒 粥 肘 帚 纣 绉 胄
zhu: 主 住 注 祝 助 猪 竹 珠 朱 株 诸 逐 筑 煮 柱 驻 铸 嘱 贮 著 蛀 蛛 拄 瞩 伫 渚 褚 杼 翥
zhua: 抓 爪 挝
zhuai: 拽 转 跩
zhuan: 转 专 赚 砖 撰 传 篆 馔 啭 颛
zhuang: 装 状 庄 撞 壮 妆 桩 幢 僮 奘
zhui: 追 坠 缀 锥 椎 赘 缒 惴
zhun: 准 谆 肫
zhuo: 桌 着 捉 卓 拙 浊 灼 酌 啄 琢 茁 焯 斫 镯 濯 擢
zi: 子 字 自 资 紫 姿 滋 仔 籽 咨 兹 孜 姊 梓 渍 淄 辎 缁 恣 訾 龇
zong: 总 宗 综 纵 棕 踪 鬃 粽 偬
zou: 走 奏 揍 邹 诹 陬 驺
zu: 组 足 族 祖 租 阻 卒 诅 俎 镞
zuan: 钻 攥 纂 赚 躜
zui: 最 嘴 罪 醉 蕞
zun: 尊 遵 樽 鳟 撙
zuo: 做 作 坐 左 座 昨 佐 唑 祚 柞 酢
`

// vkPinyinPhraseData lists whole-word shortcuts, the first candidate when the
// exact pinyin is typed (one "pinyin: phrase" per line).
var vkPinyinPhraseData = `
nihao: 你好
nihaoma: 你好吗
xiexie: 谢谢
zaijian: 再见
duibuqi: 对不起
meiguanxi: 没关系
buhaoyisi: 不好意思
duoxie: 多谢
zhongguo: 中国
zhongwen: 中文
yingwen: 英文
riben: 日本
youxi: 游戏
pengyou: 朋友
laoshi: 老师
xuesheng: 学生
dianhua: 电话
shijie: 世界
zaoshanghao: 早上好
wanshanghao: 晚上好
shengrikuaile: 生日快乐
xinniankuaile: 新年快乐
woaini: 我爱你
woxiangni: 我想你
women: 我们
tamen: 他们
nimen: 你们
shenme: 什么
weishenme: 为什么
zenmeyang: 怎么样
keyi: 可以
meiyou: 没有
zhidao: 知道
xihuan: 喜欢
gongzuo: 工作
xuexiao: 学校
yiyuan: 医院
shangdian: 商店
diannao: 电脑
shouji: 手机
kaixin: 开心
haode: 好的
xingqi: 星期
jintian: 今天
mingtian: 明天
zuotian: 昨天
xianzai: 现在
zheli: 这里
nali: 那里
xiansheng: 先生
mingzi: 名字
shijian: 时间
wenti: 问题
meiguo: 美国
beijing: 北京
yangguang: 阳光
fangfa: 方法
xuyao: 需要
lianxi: 联系
xiwang: 希望
wangluo: 网络
yinyue: 音乐
quanbu: 全部
tongguo: 通过
jiaoyu: 教育
fazhan: 发展
zhanzheng: 战争
ganjue: 感觉
dongxi: 东西
shenti: 身体
chengji: 成绩
qingwen: 请问
`

// Parsed at the first pinyin keystroke: most starts never type Chinese.
var vkPinyinTable = sync.OnceValues(func() (map[string][]string, int) { return parsePinyinTable(vkPinyinData) })
var vkPinyinPhraseTable = sync.OnceValue(func() map[string]string { return parsePinyinPhrases(vkPinyinPhraseData) })

func parsePinyinTable(data string) (map[string][]string, int) {
	table := make(map[string][]string, 512)
	maxLen := 0
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, chars, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		chars = strings.Join(strings.Fields(chars), "")
		if key == "" || chars == "" {
			continue
		}
		if len(key) > maxLen {
			maxLen = len(key)
		}
		list := table[key]
		for _, r := range chars {
			list = append(list, string(r))
		}
		table[key] = list
	}
	return table, maxLen
}

func parsePinyinPhrases(data string) map[string]string {
	phrases := make(map[string]string, 64)
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, phrase, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		phrase = strings.Join(strings.Fields(phrase), "")
		if key != "" && phrase != "" {
			phrases[key] = phrase
		}
	}
	return phrases
}

// vkPinyinSplit cuts raw into the longest complete syllables at its start and
// returns the trailing letters that do not form one yet.
func vkPinyinSplit(raw string) (segs []string, rest string) {
	syllables, maxSyl := vkPinyinTable()
	i := 0
	for i < len(raw) {
		max := len(raw) - i
		if max > maxSyl {
			max = maxSyl
		}
		matched := 0
		for l := max; l >= 1; l-- {
			if _, ok := syllables[raw[i:i+l]]; ok {
				matched = l
				break
			}
		}
		if matched == 0 {
			break
		}
		segs = append(segs, raw[i:i+matched])
		i += matched
	}
	return segs, raw[i:]
}

func vkPinyinStateFor(raw string) (cands []vkIMECand, pending, preedit string) {
	preedit = raw
	segs, rest := vkPinyinSplit(raw)
	if len(segs) == 0 {
		return []vkIMECand{{text: raw, clear: true}}, "", preedit
	}
	seen := make(map[string]bool, 8)
	add := func(text string, clear bool) {
		if text == "" || seen[text] {
			return
		}
		seen[text] = true
		cands = append(cands, vkIMECand{text: text, clear: clear})
	}
	if phrase, ok := vkPinyinPhraseTable()[raw]; ok {
		add(phrase, true)
	}
	syllables, _ := vkPinyinTable()
	prefix := ""
	for _, s := range segs[:len(segs)-1] {
		if list := syllables[s]; len(list) > 0 {
			prefix += list[0]
		}
	}
	last := segs[len(segs)-1]
	for _, ch := range syllables[last] {
		add(prefix+ch, false)
		if len(cands) >= vkIMEMaxCands {
			break
		}
	}
	if len(cands) == 0 {
		add(raw, true)
	}
	if len(cands) > vkIMEMaxCands {
		cands = cands[:vkIMEMaxCands]
	}
	return cands, rest, preedit
}

// ── Composition state ────────────────────────────────────────────────────

// vkIMESetRaw rebuilds the candidates and pre-edit for raw in the active
// layout's mode. An empty raw clears the state.
func vkIMESetRaw(raw string) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if len(raw) > vkIMEMaxRaw {
		raw = raw[:vkIMEMaxRaw]
	}
	if raw == "" {
		vkIMEReset()
		return
	}
	switch vkComposeModeFor(vkCurrentLayout()) {
	case vkComposeKana:
		// Only the romaji alphabet and the long-vowel mark can be composed.
		var b strings.Builder
		for i := 0; i < len(raw); i++ {
			c := raw[i]
			if (c >= 'a' && c <= 'z') || c == '-' {
				b.WriteByte(c)
			}
		}
		raw = b.String()
		if raw == "" {
			vkIMEReset()
			return
		}
		cands, pending, preedit := vkKanaStateFor(raw)
		vkIME = vkIMEStore{raw: raw, pending: pending, preedit: preedit, cands: cands}
	case vkComposePinyin:
		var b strings.Builder
		for i := 0; i < len(raw); i++ {
			if raw[i] >= 'a' && raw[i] <= 'z' {
				b.WriteByte(raw[i])
			}
		}
		raw = b.String()
		if raw == "" {
			vkIMEReset()
			return
		}
		cands, pending, preedit := vkPinyinStateFor(raw)
		vkIME = vkIMEStore{raw: raw, pending: pending, preedit: preedit, cands: cands}
	default:
		vkIMEReset()
	}
}

func vkIMEReset() { vkIME = vkIMEStore{} }

func vkIMECancel() bool {
	if vkIME.raw == "" {
		return false
	}
	vkIMEReset()
	return true
}

// vkIMEAbsorb feeds one typed character to the composer. It reports whether
// the composer took it; other characters commit the composition first.
func vkIMEAbsorb(text string) bool {
	mode := vkComposeModeFor(vkCurrentLayout())
	if mode == vkComposeNone || len(text) != 1 {
		return false
	}
	c := text[0]
	if c >= 'A' && c <= 'Z' {
		c += 'a' - 'A'
	}
	if c >= 'a' && c <= 'z' {
		vkIMESetRaw(vkIME.raw + string(c))
		return true
	}
	if c == '-' && mode == vkComposeKana {
		vkIMESetRaw(vkIME.raw + "-")
		return true
	}
	return false
}

// vkIMEBackspace drops the last typed letter. It reports whether a
// composition was active and consumed the press.
func vkIMEBackspace() bool {
	if vkIME.raw == "" {
		return false
	}
	vkIMESetRaw(vkIME.raw[:len(vkIME.raw)-1])
	return true
}

// vkIMECommitCandidate commits strip candidate i (0 is the default) and
// leaves any pending letters composing. It reports whether it committed.
func vkIMECommitCandidate(i int, config *Config) bool {
	if vkIME.raw == "" || i < 0 || i >= len(vkIME.cands) {
		return false
	}
	mode := vkComposeModeFor(vkCurrentLayout())
	if mode == vkComposeNone {
		vkIMEReset()
		return false
	}
	c := vkIME.cands[i]
	rest := ""
	if !c.clear {
		rest = vkIME.pending
	}
	vkIMEReset()
	vkInsertText(c.text, config)
	if rest != "" && vkComposeModeFor(vkCurrentLayout()) == mode {
		vkIMESetRaw(rest)
	}
	return true
}

// vkIMECommitDefault commits the first candidate. It reports whether a
// composition was active.
func vkIMECommitDefault(config *Config) bool {
	if vkIME.raw == "" {
		return false
	}
	return vkIMECommitCandidate(0, config)
}

// vkIMEPreeditDisplay is what the field shows at the caret for the active
// composition. Kana needs the script face to draw; without it the raw romaji
// letters stay visible instead of a row of missing-glyph marks.
func vkIMEPreeditDisplay() string {
	if vkIME.raw == "" {
		return ""
	}
	l := vkCurrentLayout()
	mode := vkComposeModeFor(l)
	if mode == vkComposeNone || vkStripModeNow() != vkStripCompose {
		return ""
	}
	if mode == vkComposeKana && vkComposeFaceReady(l) {
		return vkIME.preedit
	}
	return vkIME.raw
}

// vkTypeText inserts typed text from a key, the pad or a physical keyboard,
// composing it when the active layout has an input method.
func vkTypeText(text string, config *Config) {
	if text == "" {
		return
	}
	if vkStripModeNow() == vkStripCompose && vkComposeModeFor(vkCurrentLayout()) != vkComposeNone {
		if vkIME.raw != "" {
			if text == " " || text == "\n" {
				if vkIMECommitDefault(config) {
					return
				}
			} else if vkIMEAbsorb(text) {
				return
			} else {
				// A digit or punctuation commits the letters first.
				vkIMECommitDefault(config)
			}
		} else if vkIMEAbsorb(text) {
			return
		}
	}
	vkInsertText(text, config)
}

// ── Script face ──────────────────────────────────────────────────────────

// vkComposeFace is the downloaded Noto face that draws the layout's script:
// Noto Sans JP for kana, Noto Sans SC for Hanzi.
func vkComposeFace(l *vkLayout) (uiFontEntry, bool) {
	switch vkComposeModeFor(l) {
	case vkComposeKana:
		return uiLanguageScriptFace("ja")
	case vkComposePinyin:
		return uiLanguageScriptFace("zh-CN")
	}
	return uiFontEntry{}, false
}

// vkComposeFaceMemo is the active composing layout's script face, resolved
// once per layout and font-list change. uiScriptFacePath stats files, so it
// must not run on the render path every frame. Main thread only; the font-list
// generation is read atomically so a download landing is seen at once.
var vkComposeFaceMemo struct {
	valid    bool
	gen      uint64
	layoutID string
	mode     vkComposeMode
	entry    uiFontEntry
	hasEntry bool
	path     string
}

// vkComposeFaceCached returns the script-face state for l: the compose mode,
// the catalogue entry (when the layout has one), whether it has one, and the
// installed face path ("" while it is missing).
func vkComposeFaceCached(l *vkLayout) (mode vkComposeMode, entry uiFontEntry, hasEntry bool, path string) {
	if l == nil {
		return vkComposeNone, uiFontEntry{}, false, ""
	}
	gen := uiFontListGeneration()
	m := &vkComposeFaceMemo
	if m.valid && m.gen == gen && m.layoutID == l.ID {
		return m.mode, m.entry, m.hasEntry, m.path
	}
	mode = vkComposeModeFor(l)
	if mode != vkComposeNone {
		if e, ok := vkComposeFace(l); ok {
			entry, hasEntry = e, true
			path = uiScriptFacePath(e)
		}
	}
	m.valid, m.gen, m.layoutID, m.mode, m.entry, m.hasEntry, m.path = true, gen, l.ID, mode, entry, hasEntry, path
	return m.mode, m.entry, m.hasEntry, m.path
}

// vkComposeFaceInvalidate forces the next cached lookup to re-resolve the face.
func vkComposeFaceInvalidate() { vkComposeFaceMemo.valid = false }

// vkComposeFaceReady reports whether the layout's script can be drawn now. It
// is true when the layout needs no script face.
func vkComposeFaceReady(l *vkLayout) bool {
	mode, _, hasEntry, path := vkComposeFaceCached(l)
	return mode == vkComposeNone || !hasEntry || path != ""
}

// vkComposeFaceActivePath is the installed script face for the current layout,
// or "".
func vkComposeFaceActivePath() string {
	mode, _, _, path := vkComposeFaceCached(vkCurrentLayout())
	if mode == vkComposeNone {
		return ""
	}
	return path
}

func vkComposeScriptName(mode vkComposeMode) string {
	switch mode {
	case vkComposeKana:
		return "Japanese"
	case vkComposePinyin:
		return "Chinese"
	}
	return ""
}

// vkEnsureComposeFont makes sure the script face for layout l is on the card.
// Online it starts the normal font download, once; offline it says what the
// layout needs when explicit is set (a layout the person just picked).
func vkEnsureComposeFont(l *vkLayout, explicit bool) {
	mode, e, hasFace, path := vkComposeFaceCached(l)
	if mode == vkComposeNone || !hasFace || path != "" {
		return
	}
	if testing.Testing() {
		return
	}
	if id, _ := uiFontDownloadStatus(); id != "" {
		if explicit && id != e.ID {
			ShowToast("A font is downloading now · pick this language again after it", ToastKindInfo)
		}
		return
	}
	if !ttsAutoOnline() {
		if explicit {
			ShowToast(vkComposeScriptName(mode)+" needs the "+e.Name+" font ("+uiFontSizeLabel(e.KB)+"): it downloads when JukaHub is online", ToastKindInfo)
		}
		return
	}
	if explicit {
		ShowToast(vkComposeScriptName(mode)+" needs the "+e.Name+" font ("+uiFontSizeLabel(e.KB)+"): downloading it now", ToastKindInfo)
	}
	logInfo("vk", "keyboard layout %s: downloading %s", l.ID, e.Name)
	uiFontStartDownload(e, func(err error) {
		if err != nil {
			logWarn("vk", "keyboard layout %s: %s download failed: %v", l.ID, e.Name, err)
			ShowToast("Could not download "+e.Name+": "+uiFontProblem(err), ToastKindWarning)
			return
		}
		// Keep any composition in progress: the next frame draws it in the
		// face that just arrived.
		vkComposeFaceInvalidate()
		vkFontMemo.valid = false
		vkMemo.valid = false
		ShowToast(e.Name+" is ready: "+vkComposeScriptName(mode)+" now shows on the keyboard", ToastKindSuccess)
	})
}

// vkComposeFonts holds the opened script-face fonts by path and size. The
// shared font cache resolves every role to the UI face, so this face is kept
// apart. The set is bounded (two faces, two sizes) and lives for the run.
var vkComposeFonts = map[string]*ttf.Font{}

// vkComposeFontAt opens path at a logical size with accessibility scaling,
// like getFontSized does for the UI roles.
func vkComposeFontAt(path string, size int) *ttf.Font {
	if path == "" {
		return nil
	}
	size = a11yScaleFontSize(uiLegibleFontSize(size))
	key := path + "\n" + strconv.Itoa(size)
	if f := vkComposeFonts[key]; f != nil {
		return f
	}
	f, err := openUIFontFile(path, size)
	if err != nil {
		logWarn("vk", "compose font %s: %v", path, err)
		return nil
	}
	registerFontPath(f, path)
	vkComposeFonts[key] = f
	return f
}
