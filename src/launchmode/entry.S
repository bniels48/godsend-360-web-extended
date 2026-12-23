/*
 * Glue between the console's calling convention (Microsoft PowerPC, 64-bit
 * registers) and this plugin's C code (SysV PowerPC, 32-bit registers).
 */

/* Entry points the console calls: keep r14-r31 in full 64 bits. */
.macro lm_entry name, target
	.section .text.\name, "ax", @progbits
	.globl \name
	.type \name, @function
	.balign 4
\name:
	stwu 1, -0xe0(1)
	mflr 0
	stw 0, 0x8(1)
	.irp reg, 14,15,16,17,18,19,20,21,22,23,24,25,26,27,28,29,30,31
	std \reg, 0x50 + 8 * (\reg - 14)(1)
	.endr
	bl \target
	.irp reg, 14,15,16,17,18,19,20,21,22,23,24,25,26,27,28,29,30,31
	ld \reg, 0x50 + 8 * (\reg - 14)(1)
	.endr
	lwz 0, 0x8(1)
	mtlr 0
	addi 1, 1, 0xe0
	blr
	.size \name, .-\name
.endm

	lm_entry _start, lm_dllmain
	lm_entry lm_thread_entry, lm_thread
	lm_entry lm_hook_scene, lm_on_scene
	lm_entry lm_hook_text, lm_on_text
	lm_entry lm_hook_input, lm_on_input
	lm_entry lm_hook_frame, lm_on_frame
	lm_entry lm_hook_nav, lm_on_nav
	lm_entry lm_hook_message_slow, lm_on_message

/*
 * XuiSendMessage(obj, message) runs hundreds of times a frame. Only four
 * message kinds matter; everything else goes straight on. Kinds: 18
 * XM_SET_SHOWSTATE, 2015/2016 XM_GET/SET_SOURCE_TEXT, 2021 XM_PRESS.
 */
	.section .text.lm_hook_message, "ax", @progbits
	.globl lm_hook_message
	.type lm_hook_message, @function
	.balign 4
lm_hook_message:
	cmplwi 0, 4, 0
	beq 1f
	lwz 11, 4(4)
	cmplwi 0, 11, 18
	beq lm_hook_message_slow
	cmplwi 0, 11, 2015
	blt 1f
	cmplwi 0, 11, 2021
	ble lm_hook_message_slow
1:	lis 11, lm_real_message@ha
	lwz 11, lm_real_message@l(11)
	mtctr 11
	bctr
	.size lm_hook_message, .-lm_hook_message

/*
 * uint32_t lm_call(void *fn, const uint32_t *args, int count)
 * Calls a console function. Arguments past the eighth go to the stack, in
 * 8-byte slots with the word in the low half; 0x10-0x50 is the home area.
 */
	.section .text.lm_call, "ax", @progbits
	.globl lm_call
	.type lm_call, @function
	.balign 4
lm_call:
	stwu 1, -0x80(1)
	mflr 0
	stw 0, 0x84(1)
	mr 11, 4
	mr 12, 3
	cmpwi 0, 5, 9
	blt 1f
	lwz 0, 32(11)
	stw 0, 0x54(1)
	cmpwi 0, 5, 10
	blt 1f
	lwz 0, 36(11)
	stw 0, 0x5c(1)
1:	lwz 3, 0(11)
	lwz 4, 4(11)
	lwz 5, 8(11)
	lwz 6, 12(11)
	lwz 7, 16(11)
	lwz 8, 20(11)
	lwz 9, 24(11)
	lwz 10, 28(11)
	mtctr 12
	bctrl
	lwz 0, 0x84(1)
	mtlr 0
	addi 1, 1, 0x80
	blr
	.size lm_call, .-lm_call

/* uint32_t lm_call_size(void *fn, uint32_t obj, const float *size) */
	.section .text.lm_call_size, "ax", @progbits
	.globl lm_call_size
	.type lm_call_size, @function
	.balign 4
lm_call_size:
	stwu 1, -0x80(1)
	mflr 0
	stw 0, 0x84(1)
	mtctr 3
	mr 3, 4
	lfs 1, 0(5)
	lfs 2, 4(5)
	bctrl
	lwz 0, 0x84(1)
	mtlr 0
	addi 1, 1, 0x80
	blr
	.size lm_call_size, .-lm_call_size

/* Room for the moved instructions of each hooked function. */
	.section .text.lm_trampolines, "ax", @progbits
	.globl lm_trampolines
	.balign 128
lm_trampolines:
	.rept 6 * 32
	nop
	.endr

/*
 * The two imports; everything else is looked up by ordinal at run time.
 * Each is a 16-byte record: 1 (thunk), library 0 (xboxkrnl.exe), ordinal.
 * xex-link and then the console's loader turn it into a jump.
 */
.macro lm_import name, ordinal
	.section .xthunks.\name, "ax", @progbits
	.balign 4
	.globl \name
	.type \name, @function
\name:
	.long 0x01000000 | \ordinal
	nop
	nop
	blr
	.size \name, .-\name
.endm
	lm_import XexGetModuleHandle, 0x195
	lm_import XexGetProcedureAddress, 0x197
