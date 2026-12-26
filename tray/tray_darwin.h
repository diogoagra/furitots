#ifndef FURITO_TRAY_DARWIN_H
#define FURITO_TRAY_DARWIN_H

typedef struct {
	int separator;
	int action; // 0 = só informa
	const char *label;
	int checked;
	int enabled;
} furito_tray_item;

typedef struct {
	const void *data;
	int len;
} furito_tray_png;

// Põe o ícone na barra de menus (ou o atualiza, se já está lá). As duas
// imagens são o mesmo desenho em 18 e 36 pixels. Pode ser chamada de qualquer
// thread; tudo é copiado antes de voltar.
void furito_tray_show(furito_tray_png small, furito_tray_png large, const char *tooltip, const furito_tray_item *items, int count);
// Fechar a janela esconde o app em vez de encerrá-lo?
void furito_tray_close_hides(int on);
void furito_tray_remove(void);

#endif
