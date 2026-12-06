package test;

/* Probe.java — ordinary Java, compiled by javac and dx, not assembled by the
 * fixture generator beside it. run() holds what the DEX interpreter has to
 * execute: a counted loop, a 64-bit long, sign extension, a long shift and two
 * caught exceptions. javac_dex_test.c calls run() through the JNI layer and
 * reads the static fields these methods compute back through the JNI layer. */
public final class Probe {
    public static int loopSum;
    public static long wideBits;
    public static int signByte;
    public static int wideShift;
    public static int caught;
    public static int caughtNpe;

    public static void run() {
        int total = 0;
        for (int i = 1; i <= 10; i++) {
            total += i;
        }
        loopSum = total;                 /* 55 */

        long wide = 1L << 40;            /* 1099511627776 */
        wide = wide + 7L;                /* 1099511627783 */
        wideBits = wide;
        wideShift = (int) (wide >>> 32);  /* 256 */

        signByte = (byte) 200;           /* -56 */

        try {
            int[] a = new int[1];
            a[0] = 1;
            a[0] = a[0] / 0;
            caught = 0;
        } catch (ArithmeticException e) {
            caught = 1;
        }

        try {
            String s = null;
            s.length();
            caughtNpe = 0;
        } catch (NullPointerException e) {
            caughtNpe = 1;
        }
    }
}
