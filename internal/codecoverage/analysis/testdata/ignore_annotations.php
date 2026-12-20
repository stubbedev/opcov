<?php
/**
 * File doc.
 */

namespace Ann;

/**
 * @codeCoverageIgnore
 */
class WholeClass
{
    public function a()
    {
        return 1;
    }
}

class Methods
{
    /**
     * @codeCoverageIgnore
     */
    public function ignored()
    {
        return 1;
    }

    /**
     * @deprecated use other
     */
    public function deprecated()
    {
        return 2;
    }

    /** @deprecated */
    // a line comment after the doc
    public function deprecatedWithLineComment()
    {
        return 3;
    }

    public function lines()
    {
        $a = 1; // @codeCoverageIgnore
        // @codeCoverageIgnoreStart
        $b = 2;
        $c = 3;
        // @codeCoverageIgnoreEnd
        /* @codeCoverageIgnore */
        # @codeCoverageIgnore
        /** @codeCoverageIgnore */
        $d = 4;
        // @codeCoverageIgnoreEnd
        //@codeCoverageIgnore
        // @codeCoverageIgnore   
        return $a;
    }

    public /** @codeCoverageIgnore */ function docAfterModifier()
    {
    }
}

/** @deprecated */
trait DeprecatedTrait
{
}

/** @deprecated */
enum DeprecatedEnum
{
}

/** @deprecated */
interface DeprecatedInterface
{
}

/**
 * @codeCoverageIgnoreStart
 */
function f()
{
}

/** @deprecated */
function g()
{
}
