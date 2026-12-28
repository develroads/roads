package public

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// alike are letters and digits that are read as others: with a mark, raised, in small capitals, two in one, and those of the Cyrillic and Greek
// scripts that look like Latin ones. A capital and its small letter are always in one line, or a name would be found in one of them alone.
// Made of Unicode's compatibility decompositions; the scripts by eye.
const alike = `
0 ⁰₀⓪𜳰🯰
1 ¹₁①𜳱🯱
2 ²₂②𜳲🯲
3 ³₃③𜳳🯳
4 ⁴₄④𜳴🯴
5 ⁵₅⑤𜳵🯵
6 ⁶₆⑥𜳶🯶
7 ⁷₇⑦𜳷🯷
8 ⁸₈⑧𜳸🯸
9 ⁹₉⑨𜳹🯹
a ªÀÁÂÃÄÅàáâãäåĀāĂăĄąǍǎǞǟǠǡǺǻȀȁȂȃȦȧɑΑαАаᴀᴬᵃḀḁẠạẢảẤấẦầẨẩẪẫẬậẮắẰằẲẳẴẵẶặₐÅⱭ𜳖
b ʙΒβВвᴃᴮᵇḂḃḄḅḆḇℬ𜳗
c ÇçĆćĈĉĊċČčϲϹСсᴄᶜḈḉℂℭⅭⅽꟲ𜳘
d ÐðĎďĐđƉɖԀԁᴅᴰᵈḊḋḌḍḎḏḐḑḒḓⅅⅆⅮⅾ𜳙
e ÈÉÊËèéêëĒēĔĕĖėĘęĚěƐȄȅȆȇȨȩɛΕεЕеᴇᴱᵉḔḕḖḗḘḙḚḛḜḝẸẹẺẻẼẽẾếỀềỂểỄễỆệₑℯℰⅇ𜳚
f ƑƒᶠḞḟℱꜰꟳ𜳛
g ĜĝĞğĠġĢģǦǧǴǵɡɢᴳᵍḠḡℊꞬ𜳜
h ĤĥĦħȞȟʜʰΗηНнҺһᴴḢḣḤḥḦḧḨḩḪḫẖₕℋℌℍℎ𜳝
i ÌÍÎÏìíîïĨĩĪīĬĭĮįİıƖǏǐȈȉȊȋɩɪΙιІіᴵᵢḬḭḮḯỈỉỊịⁱℐℑℹⅈⅠⅰꞮ𜳞
j ĴĵǰʲЈјᴊᴶⅉⱼ𜳟
k ĶķĸǨǩΚκКкᴋᴷᵏḰḱḲḳḴḵₖK𜳠
l ĹĺĻļĽľŁłʟˡӀӏᴸḶḷḸḹḺḻḼḽₗℒℓⅬⅼ𜳡
m ΜμМмᴍᴹᵐḾḿṀṁṂṃₘℳⅯⅿ𜳢
n ÑñŃńŅņŇňŉŊŋǸǹɴΝνᴺṄṅṆṇṈṉṊṋⁿₙℕ𜳣
o ºÒÓÔÕÖØòóôõöøŌōŎŏŐőƟƠơǑǒǪǫǬǭȌȍȎȏȪȫȬȭȮȯȰȱɵΟοОоᴏᴼᵒṌṍṎṏṐṑṒṓỌọỎỏỐốỒồỔổỖỗỘộỚớỜờỞởỠỡỢợₒℴ𜳤
p ΡρРрᴘᴾᵖṔṕṖṗₚℙ𜳥
q Ԛԛℚꟴ𐞥𜳦
r ŔŕŖŗŘřƦȐȑȒȓʀʳᴿᵣṘṙṚṛṜṝṞṟℛℜℝ𜳧
s ŚśŜŝŞşŠšſȘșˢЅѕṠṡṢṣṤṥṦṧṨṩẛₛꜱ꟱𜳨
t ŢţŤťŦŧȚțΤτТтᴛᵀᵗṪṫṬṭṮṯṰṱẗₜ𜳩
u ÙÚÛÜùúûüŨũŪūŬŭŮůŰűŲųƯưǓǔǕǖǗǘǙǚǛǜȔȕȖȗɄʉᴜᵁᵘᵤṲṳṴṵṶṷṸṹṺṻỤụỦủỨứỪừỬửỮữỰự𜳪
v ѴѵᴠᵛᵥṼṽṾṿⅤⅴⱽ𜳫
w ŴŵʷΩωԜԝᴡᵂẀẁẂẃẄẅẆẇẈẉẘ𜳬
x ˣΧχХхẊẋẌẍₓⅩⅹ𜳭
y ÝýÿŶŷŸȲȳʏʸΥυУуҮүẎẏẙỲỳỴỵỶỷỸỹ𜳮
z ŹźŻżŽžƵƶΖζᴢᶻẐẑẒẓẔẕℤℨ𜳯
ae Ææ
dz ǄǅǆǱǲǳ
ff ﬀ
ffi ﬃ
ffl ﬄ
fi ﬁ
fl ﬂ
ij Ĳĳ
lj Ǉǈǉ
nj Ǌǋǌ
oe Œœ
ss ßẞ
st ﬅﬆ
th Þþ
`

var alikes = sync.OnceValue(func() map[rune]string {
	m := map[rune]string{}
	all := strings.Fields(alike + composed)
	for i := 0; i+1 < len(all); i += 2 {
		for _, r := range all[i+1] {
			m[r] = all[i]
		}
	}
	return m
})

const small = "abcdefghijklmnopqrstuvwxyz"

// plainly is what a character that is not ASCII is read as, lowercase: letters or digits; "" where it is none. hidden is that nobody sees it,
// or that it is a mark on the letter before.
func plainly(r rune) (s string, hidden bool) {
	switch {
	case r >= 0xff01 && r <= 0xff5e: // full width
		if r -= 0xfee0; !letter(byte(r)) && !digit(byte(r)) {
			return "", false
		}
		return string(unicode.ToLower(r)), false
	case r >= 0x1d400 && r <= 0x1d6a3: // mathematical alphabets: 26 capitals and 26 small ones, again and again
		return at(small, (r-0x1d400)%26), false
	case r >= 0x1d7ce && r <= 0x1d7ff:
		return at("0123456789", (r-0x1d7ce)%10), false
	case r >= 0x24b6 && r <= 0x24e9: // in circles
		return at(small, (r-0x24b6)%26), false
	case r >= 0x1f130 && r <= 0x1f149, r >= 0x1f150 && r <= 0x1f169, r >= 0x1f170 && r <= 0x1f189: // in squares, and on black
		return at(small, (r-0x1f130)%32), false
	case r >= 0x1f1e6 && r <= 0x1f1ff: // the letters of flags
		return at(small, r-0x1f1e6), false
	case r >= 0xac00 && r <= 0xd7a3: // Hangul's syllables, of two letters or three
		r -= 0xac00
		s = string([]rune{0x1100 + r/588, 0x1161 + r%588/28, 0x11a7 + r%28})
		if r%28 == 0 {
			s = s[:len("\u1100\u1161")]
		}
		return s, false
	}
	if s := alikes()[r]; s != "" {
		return s, false
	}
	switch r {
	case 0x115f, 0x1160, 0x3164, 0xffa0, 0x17b4, 0x17b5, 0x2800: // letters and signs that nobody sees
		return "", true
	}
	if unicode.In(r, unicode.M, unicode.Cf) {
		return "", true
	}
	if unicode.IsLetter(r) || unicode.IsNumber(r) {
		if r = unicode.ToLower(unicode.ToUpper(r)); alikes()[r] != "" { // one small letter for all that share a capital, as the two of sigma
			return alikes()[r], false
		}
		return string(r), false
	}
	return "", false
}

func at(of string, i rune) string { return of[i : i+1] }

func letter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' || c >= utf8.RuneSelf }

func digit(c byte) bool { return c >= '0' && c <= '9' }
