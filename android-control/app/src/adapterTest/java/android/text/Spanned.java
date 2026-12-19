package android.text;

public interface Spanned extends CharSequence {
    <T> T[] getSpans(int start, int end, Class<T> kind);
}
