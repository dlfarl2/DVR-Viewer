//go:build linux

package main

// Wails takes the window full screen with GTK but leaves its menu bar (File, Edit) showing
// at the top. The menu bar is hidden while the window is full screen and shown afterwards.

/*
#cgo linux pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>
#include <string.h>

static void setMenuBars(GtkWidget *w, gboolean show) {
	if (GTK_IS_MENU_BAR(w)) {
		gtk_widget_set_visible(w, show);
		return;
	}
	if (GTK_IS_CONTAINER(w)) {
		GList *kids = gtk_container_get_children(GTK_CONTAINER(w));
		for (GList *l = kids; l != NULL; l = l->next) setMenuBars(GTK_WIDGET(l->data), show);
		g_list_free(kids);
	}
}

static gboolean menuBarsIdle(gpointer data) {
	gboolean show = GPOINTER_TO_INT(data);
	GList *wins = gtk_window_list_toplevels();
	for (GList *l = wins; l != NULL; l = l->next) setMenuBars(GTK_WIDGET(l->data), show);
	g_list_free(wins);
	return G_SOURCE_REMOVE;
}

// GTK may only be used on its main thread.
static void showMenuBars(int show) { g_idle_add(menuBarsIdle, GINT_TO_POINTER(show)); }

// Menu titles in the app's language: a table of "from" and "to" titles, applied to every
// menu item of every window (menus hang off their items, so those are walked too).
typedef struct { int n; char **from; char **to; } relabelTable;

static void relabelWidget(GtkWidget *w, relabelTable *t, int depth) {
	if (depth > 8) return;
	if (GTK_IS_MENU_ITEM(w)) {
		const char *label = gtk_menu_item_get_label(GTK_MENU_ITEM(w));
		if (label) {
			for (int i = 0; i < t->n; i++) {
				if (strcmp(label, t->from[i]) == 0) { gtk_menu_item_set_label(GTK_MENU_ITEM(w), t->to[i]); break; }
			}
		}
		GtkWidget *sub = gtk_menu_item_get_submenu(GTK_MENU_ITEM(w));
		if (sub) relabelWidget(sub, t, depth + 1);
	}
	if (GTK_IS_CONTAINER(w)) {
		GList *kids = gtk_container_get_children(GTK_CONTAINER(w));
		for (GList *l = kids; l != NULL; l = l->next) relabelWidget(GTK_WIDGET(l->data), t, depth + 1);
		g_list_free(kids);
	}
}

static gboolean relabelIdle(gpointer data) {
	relabelTable *t = data;
	GList *wins = gtk_window_list_toplevels();
	for (GList *l = wins; l != NULL; l = l->next) relabelWidget(GTK_WIDGET(l->data), t, 0);
	g_list_free(wins);
	for (int i = 0; i < t->n; i++) { free(t->from[i]); free(t->to[i]); }
	free(t->from); free(t->to); free(t);
	return G_SOURCE_REMOVE;
}

static relabelTable *newTable(int n) {
	relabelTable *t = malloc(sizeof *t);
	t->n = n; t->from = calloc(n, sizeof(char *)); t->to = calloc(n, sizeof(char *));
	return t;
}
static void setEntry(relabelTable *t, int i, char *from, char *to) { t->from[i] = from; t->to[i] = to; }
static void relabelLater(relabelTable *t) { g_idle_add(relabelIdle, t); }
*/
import "C"

// showMenuBar hides the window's menu bar (false) or shows it again (true).
func showMenuBar(show bool) {
	v := 0
	if show {
		v = 1
	}
	C.showMenuBars(C.int(v))
}

// relabelMenus changes the window's menu titles that are keys of m to their values.
func relabelMenus(m map[string]string) {
	if len(m) == 0 {
		return
	}
	t := C.newTable(C.int(len(m)))
	i := 0
	for from, to := range m {
		C.setEntry(t, C.int(i), C.CString(from), C.CString(to)) // freed by relabelIdle
		i++
	}
	C.relabelLater(t)
}
