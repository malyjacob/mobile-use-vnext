package com.mobileuse.vnext;

import static android.opengl.GLES20.*;

import android.opengl.GLES11Ext;

import com.mobileuse.vnext.shizuku.VisualThumbnailSampler.Size;

import java.nio.ByteBuffer;
import java.nio.FloatBuffer;
import java.util.function.BooleanSupplier;

/**
 * GL-thread only. Programs live with the EGL context. Pixel attachments live for one read.
 *
 * <p>The {@code transform} passed to {@link #read} is already composed with the display
 * rotation by {@link DisplayRotationMatrix} ({@code M_ST * M_rot(r)}), and {@code size}
 * carries the rotated logical target dimensions, so staged reduction stays unchanged.</p>
 */
final class VisualGlSampler {
    private static final String VERTEX =
            "attribute vec2 position;\n"
            + "varying highp vec2 uv;\n"
            + "void main() { gl_Position=vec4(position,0.,1.); uv=position*.5+.5; }\n";
    private static final String OES_FRAGMENT =
            "#extension GL_OES_EGL_image_external : require\n"
            + "precision highp float;\n"
            + "uniform samplerExternalOES source;\n"
            + "uniform mat4 transform;\n"
            + "varying highp vec2 uv;\n"
            + "void main() { gl_FragColor=texture2D(source,(transform*vec4(uv,0.,1.)).xy); }\n";
    // For the residual, usually non-integral reduction, sample four quadrant centers.
    // Each preceding 2:1 linear pass already averages the corresponding 2x2 pixels.
    private static final String REDUCE_FRAGMENT =
            "precision highp float;\n"
            + "uniform sampler2D source;\n"
            + "uniform vec2 offsetUV;\n"
            + "varying highp vec2 uv;\n"
            + "void main() {\n"
            + "  vec2 d=offsetUV;\n"
            + "  if (d.x==0. && d.y==0.) { gl_FragColor=texture2D(source,uv); return; }\n"
            + "  vec2 e=vec2(d.x,-d.y);\n"
            + "  gl_FragColor=.25*(texture2D(source,uv-d)+texture2D(source,uv+d)"
            + " +texture2D(source,uv-e)+texture2D(source,uv+e));\n"
            + "}\n";

    private int external, reduce;
    private int transformLocation, offsetLocation;

    private static int link(String fragment) {
        int vertex = VirtualDisplayRenderer.compileShader(GL_VERTEX_SHADER, VERTEX);
        int pixel = 0, program = 0;
        try {
            pixel = VirtualDisplayRenderer.compileShader(GL_FRAGMENT_SHADER, fragment);
            program = glCreateProgram();
            glAttachShader(program, vertex);
            glAttachShader(program, pixel);
            glBindAttribLocation(program, 0, "position");
            glLinkProgram(program);
            int[] status = new int[1];
            glGetProgramiv(program, GL_LINK_STATUS, status, 0);
            if (status[0] != GL_TRUE) throw new IllegalStateException();
            int linked = program;
            program = 0;
            return linked;
        } finally {
            if (program != 0) glDeleteProgram(program);
            if (pixel != 0) glDeleteShader(pixel);
            glDeleteShader(vertex);
        }
    }

    void release() {
        if (external != 0) glDeleteProgram(external);
        if (reduce != 0) glDeleteProgram(reduce);
        external = reduce = 0;
    }

    byte[] read(Size size, long frame, int texture, float[] transform, FloatBuffer quad,
            BooleanSupplier active) {
        int w = size.width, h = size.height;
        int tw = size.thumbWidth, th = size.thumbHeight;
        int[] fbo = new int[1], textures = new int[2];
        try {
            if (external == 0) {
                external = link(OES_FRAGMENT);
                transformLocation = glGetUniformLocation(external, "transform");
            }
            if (!active.getAsBoolean()) return null;
            if (reduce == 0) {
                reduce = link(REDUCE_FRAGMENT);
                offsetLocation = glGetUniformLocation(reduce, "offsetUV");
            }
            if (transformLocation < 0 || offsetLocation < 0) return null;
            glGenFramebuffers(1, fbo, 0);
            glGenTextures(2, textures, 0);
            if (fbo[0] == 0 || textures[0] == 0 || textures[1] == 0) return null;
            glBindFramebuffer(GL_FRAMEBUFFER, fbo[0]);
            glActiveTexture(GL_TEXTURE0);
            quad.position(0);
            glVertexAttribPointer(0, 2, GL_FLOAT, false, 16, quad);
            glEnableVertexAttribArray(0);
            // Alternating textures ensure the destination is never sampled in its own draw.
            for (int level = 0; ; level++) {
                if (!active.getAsBoolean()) return null;
                int nextW = VisualSample.nextSide(w, tw), nextH = VisualSample.nextSide(h, th);
                int target = textures[level & 1];
                glBindTexture(GL_TEXTURE_2D, target);
                glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_LINEAR);
                glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
                glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
                glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
                glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA, nextW, nextH, 0, GL_RGBA,
                        GL_UNSIGNED_BYTE, null);
                glFramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_TEXTURE_2D, target, 0);
                if (glCheckFramebufferStatus(GL_FRAMEBUFFER) != GL_FRAMEBUFFER_COMPLETE) return null;
                glViewport(0, 0, nextW, nextH);
                if (level == 0) {
                    glUseProgram(external);
                    glBindTexture(GLES11Ext.GL_TEXTURE_EXTERNAL_OES, texture);
                    glUniformMatrix4fv(transformLocation, 1, false, transform, 0);
                } else {
                    glUseProgram(reduce);
                    glBindTexture(GL_TEXTURE_2D, textures[1 - (level & 1)]);
                    glUniform2f(offsetLocation, nextW == tw && nextW < w ? .25f / tw : 0f,
                            nextH == th && nextH < h ? .25f / th : 0f);
                }
                glDrawArrays(GL_TRIANGLE_STRIP, 0, 4);
                if (glGetError() != GL_NO_ERROR) return null;
                w = nextW;
                h = nextH;
                if (w == tw && h == th) break;
            }
            if (!active.getAsBoolean()) return null;
            ByteBuffer rgba = ByteBuffer.allocateDirect(tw * th * 4);
            glReadPixels(0, 0, tw, th, GL_RGBA, GL_UNSIGNED_BYTE, rgba);
            if (glGetError() != GL_NO_ERROR || !active.getAsBoolean()) return null;
            return size.rendererFrame(frame, rgba);
        } finally {
            // Preview resets viewport, texture, program and both vertex arrays on each draw.
            glDisableVertexAttribArray(0);
            glBindFramebuffer(GL_FRAMEBUFFER, 0);
            glBindTexture(GL_TEXTURE_2D, 0);
            glUseProgram(0);
            glDeleteFramebuffers(1, fbo, 0);
            glDeleteTextures(2, textures, 0);
            glGetError();
        }
    }
}
