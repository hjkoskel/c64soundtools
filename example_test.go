package c64soundtools_test

import (
	"fmt"

	snd "github.com/hjkoskel/c64soundtools"
	"github.com/hjkoskel/c64soundtools/arrange"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/tune"
)

// A music file becomes a .sid file. The bytes may come from a file, a network or a web page.
func Example() {
	data := files(nil)["music/song.mid"]

	sc, _, err := snd.ReadMusic(data, snd.ReadOptions{})
	if err != nil {
		fmt.Println(err)
		return
	}
	var bank tune.Bank // tunes in one bank share instruments and repeated parts
	_, report, err := arrange.Into(&bank, sc, arrange.Options{Name: "title", Loop: true})
	if err != nil {
		fmt.Println(err)
		return
	}
	bytes, _, err := bank.Encode() // for mus_bank in your own program
	if err != nil {
		fmt.Println(err)
		return
	}
	sid, err := player.Music(bytes, player.Info{Title: "Title"})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(report.Notes, "notes,", report.Dropped, "left out,", sid.Songs, "song")
	// Output: 40 notes, 0 left out, 1 song
}
