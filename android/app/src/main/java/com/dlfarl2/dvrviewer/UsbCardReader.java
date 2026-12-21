package com.dlfarl2.dvrviewer;

import android.hardware.usb.UsbConstants;
import android.hardware.usb.UsbDevice;
import android.hardware.usb.UsbDeviceConnection;
import android.hardware.usb.UsbEndpoint;
import android.hardware.usb.UsbInterface;
import android.hardware.usb.UsbManager;
import android.util.Log;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;

/**
 * Read-only access to a USB card reader using the USB Mass Storage "Bulk-Only Transport"
 * protocol and SCSI commands. Only INQUIRY, TEST UNIT READY, REQUEST SENSE and READ(10)
 * are ever sent, so nothing on the card can be changed.
 */
final class UsbCardReader implements mobile.Device {
    /** The card refused a command (e.g. a bad or out-of-range sector); the USB link is fine. */
    static final class ScsiFailed extends IOException {
        ScsiFailed(String m) { super(m); }
    }

    private static final String TAG = "DvrUsb";
    private static final int TIMEOUT_MS = 5000;
    private static final int SECTOR = 512;
    /** Where a Teswell master header can be, in the vendor player's order (see dvr/card.go). */
    private static final long[] HEADER_SECTORS = {0L, 204800L, 20480000L, 512000000L};

    final UsbDevice device;
    private final UsbDeviceConnection conn;
    private final UsbInterface intf;
    private final UsbEndpoint in;
    private final UsbEndpoint out;
    private final int maxTransfer;
    private int lun;
    private long sectorCount; // card size in 512-byte sectors (0 = unknown)
    private int tag = 1;
    private boolean closed;
    private boolean released;

    /** Returns the mass-storage (bulk-only) interface of a device, or null. */
    static UsbInterface massStorageInterface(UsbDevice d) {
        for (int i = 0; i < d.getInterfaceCount(); i++) {
            UsbInterface f = d.getInterface(i);
            if (f.getInterfaceClass() == UsbConstants.USB_CLASS_MASS_STORAGE
                    && f.getInterfaceProtocol() == 0x50 && f.getEndpointCount() >= 2) {
                return f;
            }
        }
        return null;
    }

    /**
     * Opens the reader and finds the slot (LUN) holding a DVR card.
     * Throws if the reader can't be opened or no slot holds a DVR card.
     */
    static UsbCardReader open(UsbManager manager, UsbDevice d) throws IOException {
        UsbInterface f = massStorageInterface(d);
        if (f == null) throw new IOException("Not a card reader");
        UsbDeviceConnection c = manager.openDevice(d);
        if (c == null) throw new IOException("Couldn't open the card reader (USB permission?)");
        if (!c.claimInterface(f, true)) {
            c.close();
            throw new IOException("Couldn't take control of the card reader");
        }
        UsbCardReader r;
        try {
            r = new UsbCardReader(d, c, f);
        } catch (IOException e) {
            c.releaseInterface(f);
            c.close();
            throw e;
        }
        try {
            r.selectDvrLun();
        } catch (IOException e) {
            r.close();
            throw e;
        }
        return r;
    }

    private UsbCardReader(UsbDevice d, UsbDeviceConnection c, UsbInterface f) throws IOException {
        device = d;
        conn = c;
        intf = f;
        UsbEndpoint i = null, o = null;
        for (int k = 0; k < f.getEndpointCount(); k++) {
            UsbEndpoint e = f.getEndpoint(k);
            if (e.getType() != UsbConstants.USB_ENDPOINT_XFER_BULK) continue;
            if (e.getDirection() == UsbConstants.USB_DIR_IN) i = e; else o = e;
        }
        if (i == null || o == null) throw new IOException("Card reader has no bulk endpoints");
        in = i;
        out = o;
        maxTransfer = 16384; // safe for every Android version and controller
    }

    private void selectDvrLun() throws IOException {
        int maxLun = 0;
        byte[] b = new byte[1];
        // GET MAX LUN (class request); readers with one slot may stall it.
        if (conn.controlTransfer(0xA1, 0xFE, 0, intf.getId(), b, 1, TIMEOUT_MS) == 1) {
            maxLun = b[0] & 0x0f;
        }
        IOException last = new IOException("No DVR card found in the card reader. Is the card inserted?");
        for (int l = 0; l <= maxLun; l++) {
            lun = l;
            try {
                inquiry();
                waitReady();
                sectorCount = readCapacity();
                for (long hs : HEADER_SECTORS) {
                    if (sectorCount > 0 && hs >= sectorCount) continue;
                    byte[] h;
                    try {
                        h = read(hs, 1);
                    } catch (ScsiFailed e) {
                        continue; // that sector can't be read on this card: try the next place
                    }
                    if (h.length >= 7 && new String(h, 0, 7, "US-ASCII").equals("Teswell")) {
                        Log.i(TAG, "DVR card found on LUN " + l + " (header at sector " + hs + ")");
                        return;
                    }
                }
            } catch (IOException e) {
                Log.w(TAG, "LUN " + l + ": " + e.getMessage());
                if (maxLun == 0) last = new IOException("Couldn't read the card: " + e.getMessage(), e);
            }
        }
        throw last;
    }

    private void waitReady() throws IOException {
        IOException err = null;
        for (int t = 0; t < 10; t++) {
            try {
                command(new byte[]{0x00, 0, 0, 0, 0, 0}, null, 0); // TEST UNIT READY
                return;
            } catch (IOException e) {
                err = e;
                requestSense();
                try { Thread.sleep(200); } catch (InterruptedException ignored) { }
            }
        }
        throw new IOException("Card not ready (is a card in the reader?)", err);
    }

    /** READ CAPACITY(10): the card's size in 512-byte sectors, or 0 if it can't be read. */
    private long readCapacity() throws IOException {
        byte[] buf = new byte[8];
        try {
            command(new byte[]{0x25, 0, 0, 0, 0, 0, 0, 0, 0, 0}, buf, 8);
        } catch (ScsiFailed e) {
            requestSense();
            return 0;
        }
        ByteBuffer b = ByteBuffer.wrap(buf).order(ByteOrder.BIG_ENDIAN);
        long lastLba = b.getInt(0) & 0xffffffffL;
        int blockLen = b.getInt(4);
        if (blockLen != SECTOR) throw new IOException("Unsupported card block size " + blockLen);
        if (lastLba == 0xffffffffL) return 0; // over 2 TB: size unknown, reads still work
        Log.i(TAG, "card size " + (lastLba + 1) + " sectors");
        return lastLba + 1;
    }

    @Override
    public long sectorCount() {
        return sectorCount;
    }

    private void inquiry() throws IOException {
        byte[] buf = new byte[36];
        command(new byte[]{0x12, 0, 0, 0, 36, 0}, buf, 36);
    }

    private void requestSense() {
        try {
            byte[] buf = new byte[18];
            command(new byte[]{0x03, 0, 0, 0, 18, 0}, buf, 18);
        } catch (IOException ignored) {
        }
    }

    @Override
    public synchronized byte[] readSectors(long sector, int count) throws Exception {
        if (closed) throw new IOException("The card reader was disconnected");
        try {
            return read(sector, count);
        } catch (ScsiFailed e) {
            // The card refused the read (bad or missing sector): report it at once rather
            // than resetting the reader, so other reads aren't held up.
            requestSense();
            throw e;
        } catch (IOException e) {
            // One recovery attempt: reset the transport and try again.
            Log.w(TAG, "read failed at " + sector + ", retrying: " + e.getMessage());
            resetRecovery();
            requestSense();
            return read(sector, count);
        }
    }

    private byte[] read(long sector, int count) throws IOException {
        byte[] data = new byte[count * SECTOR];
        int done = 0;
        while (done < count) {
            int n = Math.min(count - done, 2048);
            long lba = sector + done;
            byte[] cb = {0x28, 0,
                    (byte) (lba >> 24), (byte) (lba >> 16), (byte) (lba >> 8), (byte) lba,
                    0, (byte) (n >> 8), (byte) n, 0}; // READ(10)
            byte[] chunk = new byte[n * SECTOR];
            command(cb, chunk, chunk.length);
            System.arraycopy(chunk, 0, data, done * SECTOR, chunk.length);
            done += n;
        }
        return data;
    }

    /** Sends one command block; dataIn (if any) receives exactly len bytes from the device. */
    private void command(byte[] cb, byte[] dataIn, int len) throws IOException {
        int t = tag++;
        ByteBuffer cbw = ByteBuffer.allocate(31).order(ByteOrder.LITTLE_ENDIAN);
        cbw.putInt(0x43425355); // 'USBC'
        cbw.putInt(t);
        cbw.putInt(len);
        cbw.put((byte) (len > 0 ? 0x80 : 0x00)); // data direction: device to host
        cbw.put((byte) lun);
        cbw.put((byte) cb.length);
        cbw.put(cb);
        byte[] cbwBytes = cbw.array();
        if (conn.bulkTransfer(out, cbwBytes, 31, TIMEOUT_MS) != 31) {
            resetRecovery();
            throw new IOException("USB command failed");
        }
        int got = 0;
        boolean stalled = false;
        while (got < len) {
            int n = conn.bulkTransfer(in, dataIn, got, Math.min(maxTransfer, len - got), TIMEOUT_MS);
            if (n < 0) {
                stalled = true;
                clearHalt(in);
                break;
            }
            if (n == 0) break;
            got += n;
        }
        byte[] csw = new byte[13];
        int n = conn.bulkTransfer(in, csw, 13, TIMEOUT_MS);
        if (n != 13) {
            clearHalt(in);
            n = conn.bulkTransfer(in, csw, 13, TIMEOUT_MS);
        }
        ByteBuffer c = ByteBuffer.wrap(csw).order(ByteOrder.LITTLE_ENDIAN);
        if (n != 13 || c.getInt(0) != 0x53425355 /* 'USBS' */ || c.getInt(4) != t) {
            resetRecovery();
            throw new IOException("USB status error");
        }
        int status = csw[12];
        if (status == 2) { // phase error: the transport needs resetting
            resetRecovery();
            throw new IOException("USB phase error");
        }
        if (status != 0 || stalled || got < len) {
            throw new ScsiFailed("SCSI command 0x" + Integer.toHexString(cb[0] & 0xff) + " failed (status " + status + ")");
        }
    }

    private void clearHalt(UsbEndpoint e) {
        // CLEAR_FEATURE(ENDPOINT_HALT)
        conn.controlTransfer(0x02, 0x01, 0, e.getAddress(), null, 0, TIMEOUT_MS);
    }

    private void resetRecovery() {
        // Bulk-Only Mass Storage Reset, then clear both endpoints.
        conn.controlTransfer(0x21, 0xFF, 0, intf.getId(), null, 0, TIMEOUT_MS);
        clearHalt(in);
        clearHalt(out);
    }

    /** Marks the reader as gone (unplugged) without touching the USB connection. */
    synchronized void markDisconnected() {
        closed = true;
    }

    @Override
    public synchronized void close() {
        if (released) return;
        released = true;
        closed = true;
        try {
            conn.releaseInterface(intf);
        } catch (Exception ignored) {
        }
        conn.close();
    }
}
