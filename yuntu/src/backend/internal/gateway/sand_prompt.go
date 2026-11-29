package gateway

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Only treat an explicit output directive as a constraint. Shot timings, source
// dimensions and quoted dialogue can all legitimately differ from the output.
const sandDirectiveStart = `(?im)(?:^|[。；;，,、｜|【])\s*`
const sandAssignment = `\s*(?:严格(?:为|控制在)|控制在|为|是)?\s*[:：=]?\s*(?:大约|约)?\s*`
const sandWidthHeight = `(\d{1,5})\s*[:：]\s*(\d{1,5})`
const sandVideoRequest = `(?:(?:请)?(?:生成|制作|创作|拍摄)(?:一段|一条|一个)?|一段|一条)\s*`
const sandOrientation = `(?:竖屏|横屏|竖版|横版)`
const sandVideoNoun = `(?:的)?` + sandOrientation + `?(?:视频|短片|影片|广告片)`
const sandDurationLabel = `(?:视频总时长|总时长|成片时长|输出时长|目标时长|视频时长|【?本次片段｜时长|(?:output |total |video )?duration|时长)`
const sandRatioLabel = `(?:(?:成片|输出|目标|视频|画面)?(?:宽高比|画幅(?:比(?:例)?)?|比例)|(?:output )?aspect\s*ratio)`

const sandRequestStart = sandDirectiveStart + `(?:` + sandVideoRequest + `)?`

var sandPromptDuration = regexp.MustCompile(sandRequestStart +
	sandDurationLabel + sandAssignment + `(\d+(?:\.\d+)?)\s*(?:秒|seconds?\b|s\b)`)

var sandRequestedVideoDuration = regexp.MustCompile(sandDirectiveStart +
	sandVideoRequest + `(?:大约|约)?\s*(\d+(?:\.\d+)?)\s*秒(?:[\s、，,]+\d+(?:\.\d+)?\s*fps\b|(?:[\s、，,]*` +
	sandWidthHeight + `)?\s*(?:` + sandVideoNoun + `|` + sandOrientation + `))`)

var sandEnglishVideoDuration = regexp.MustCompile(sandDirectiveStart +
	`(?:create|generate|make)\s+(?:an?\s+)?(\d+(?:\.\d+)?)[ -]+seconds?\s+(?:video|film|clip)\b`)

var sandDurationFlag = regexp.MustCompile(`(?i)(?:^|\s)--dur(?:ation)?[=\s]+(-?\d+(?:\.\d+)?)\b`)
var sandAdaptiveDirective = regexp.MustCompile(`(?:` + sandRequestStart +
	`(?:` + sandDurationLabel + `|` + sandRatioLabel + `)` + sandAssignment +
	`|(?i)(?:^|\s)--(?:dur(?:ation)?|ar|rt|aspect-ratio)[=\s]+)(?i:auto(?:matic)?|adaptive|自适应|自动)(?:\s|$|[.,;，。；、】])`)

var sandPromptRatio = regexp.MustCompile("(?:" + sandRequestStart +
	sandRatioLabel + sandAssignment + `|(?:^|\s)--(?:ar|rt|aspect-ratio)[=\s]+)` + sandWidthHeight + `\b`)

var sandRequestedVideoRatio = regexp.MustCompile(sandDirectiveStart + sandVideoRequest +
	`(?:(?:大约|约)?\s*\d+(?:\.\d+)?\s*秒[\s、，,]*)?` + sandWidthHeight + `\s*(?:` + sandVideoNoun + `|` + sandOrientation + `)`)

var sandOrientedRatio = regexp.MustCompile(sandDirectiveStart + sandWidthHeight + `\s*` + sandOrientation)
var sandSentenceBreak = regexp.MustCompile(`[。；;\n]`)
var sandClauseBreak = regexp.MustCompile(`[、，,]`)

const sandShotNumber = `[一二三四五六七八九十\d]+`
const sandNumberedShot = `(?:第` + sandShotNumber + `(?:个)?镜(?:头)?|镜头\s*` + sandShotNumber + `)`

var sandLocalSubject = regexp.MustCompile(`(?i)^\s*(?:(` + sandNumberedShot + `)|(?:原始?|来?源|参考|输入)(?:视频|素材|片段|片|图片?)|(?:单个?|分)镜(?:头)?|(?:source|reference|input|shot)\b)\s*[:：]?\s*`)
var sandLocalFormat = regexp.MustCompile(`(?i)时长|画幅|比例|宽高比|\d+\s*(?:秒|[:：x×]\s*\d)|\b(?:duration|aspect|seconds?)\b`)
var sandOutputSubject = regexp.MustCompile(`(?i)^\s*(?:成片|输出|目标|视频总时长|总时长|生成|制作|创作|拍摄|(?:output|target|total)\b)`)

// A bare field following “参考图，” or “镜头一，” describes that input or shot
// until a new sentence or an explicit output subject. Keep suffix flags live.
func sandOutputDirectives(prompt string) string {
	sentences := sandSentenceBreak.Split(prompt, -1)
	for i, sentence := range sentences {
		clauses := sandClauseBreak.Split(sentence, -1)
		local := false
		for j, clause := range clauses {
			if subject := sandLocalSubject.FindStringSubmatchIndex(clause); subject != nil {
				description := clause[subject[1]:]
				// A numbered shot, standalone heading or local format scopes later fields.
				// A creative note such as “参考图仅用于风格” leaves output fields available.
				local = subject[2] >= 0 || description == "" || sandLocalFormat.MatchString(description)
			} else if sandOutputSubject.MatchString(clause) {
				local = false
			}
			if local {
				clauses[j] = ""
				if suffix := strings.Index(clause, "--"); suffix >= 0 {
					clauses[j] = " " + clause[suffix:]
				}
			}
		}
		sentences[i] = strings.Join(clauses, "，")
	}
	return strings.Join(sentences, "\n")
}

// ValidateSandPromptFormat leaves creative text intact and reports mismatched
// production specs before submitting a paid MAGI-2 job.
func ValidateSandPromptFormat(prompt string, duration int, aspect string) error {
	prompt = sandOutputDirectives(prompt)
	if sandAdaptiveDirective.MatchString(prompt) {
		return fmt.Errorf("Sand AI 内测版要求固定时长和画幅，请删除提示词中的自动参数或改为 %d 秒、%s", duration, aspect)
	}
	for _, directive := range []*regexp.Regexp{sandPromptDuration, sandRequestedVideoDuration, sandEnglishVideoDuration, sandDurationFlag} {
		for _, match := range directive.FindAllStringSubmatch(prompt, -1) {
			seconds, _ := strconv.ParseFloat(match[1], 64)
			if seconds != float64(duration) {
				return fmt.Errorf("Sand AI 提示词指定成片时长 %s 秒，生成参数为 %d 秒，请将两处时长设为一致", match[1], duration)
			}
		}
	}
	width, height, _ := strings.Cut(aspect, ":")
	w, _ := strconv.Atoi(width)
	h, _ := strconv.Atoi(height)
	for _, directive := range []*regexp.Regexp{sandPromptRatio, sandRequestedVideoRatio, sandOrientedRatio} {
		for _, match := range directive.FindAllStringSubmatch(prompt, -1) {
			pw, _ := strconv.Atoi(match[1])
			ph, _ := strconv.Atoi(match[2])
			if pw == 0 || ph == 0 || pw*h != ph*w {
				return fmt.Errorf("Sand AI 提示词指定成片画幅 %s:%s，生成参数为 %s，请将两处画幅设为一致", match[1], match[2], aspect)
			}
		}
	}
	return nil
}
