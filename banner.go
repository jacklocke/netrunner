package main

import "fmt"

// banner è il logo mostrato nella console all'avvio: il disegno in
// caratteri Braille e, sotto, la scritta.
const banner = `
                                     ⢀⣤⣀
                                    ⢀⡼⣝⣿⠁
                                   ⢠⡾⣝⣾⠯
                                  ⢠⣾⣛⢾⠿
                                 ⢠⣿⡳⣼⠟
                                ⣸⣟⢶⣽⠛
                             ⣾⣿⣿⣷⣮⣿⠛
                             ⢣⡿⠎⣻⣿⣧⡄
                            ⡰⠋⢡⡾⢏⣏⣭⠟
                          ⢀⡞⠁⣴⡿⠇⠁
                         ⡠⠋⣠⣾⡿⠁
                       ⢠⡞⠁⣴⣿⠏
                      ⡴⠋⣰⣾⡏⠁
                    ⣠⠎⣀⣾⡿⠃
                  ⢀⡜⠃⣤⣿⠏⠁

  █▄  █ █▀▀▀▀ ▀▀█▀▀ █▀▀▀▄ █   █ █▄  █ █▄  █ █▀▀▀▀ █▀▀▀▄
  █ ▀▄█ █▀▀▀    █   █▀▀█  █   █ █ ▀▄█ █ ▀▄█ █▀▀▀  █▀▀█
  ▀   ▀ ▀▀▀▀▀   ▀   ▀   ▀  ▀▀▀  ▀   ▀ ▀   ▀ ▀▀▀▀▀ ▀   ▀
                                      ssh · rdp · ping

`

// clearScreen pulisce il terminale (schermo e cronologia di scorrimento) e
// porta il cursore in alto. Serve quando NetRunner è lanciato da un terminale
// già in uso; in una console nuova non cambia nulla. Non usa cls né una shell:
// solo sequenze ANSI, e solo se l'output è davvero un terminale.
func clearScreen() {
	if enableVT() {
		fmt.Print("\x1b[H\x1b[2J\x1b[3J")
	}
}
